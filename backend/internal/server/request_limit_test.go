package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protowire"

	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1/nazobuv1connect"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/oauth"
)

// newRequestLimitTestServer は、本番と同じ登録関数と共通ハンドラでサーバを立てる。
// どのメソッドも unimplemented を返すので、これが返れば「上限を通過してメソッドまで届いた」と分かる。
func newRequestLimitTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	registerRPCHandlers(
		mux,
		nazobuv1connect.UnimplementedUserServiceHandler{},
		nazobuv1connect.UnimplementedMyPageServiceHandler{},
		nazobuv1connect.UnimplementedEventServiceHandler{},
		nazobuv1connect.UnimplementedTicketServiceHandler{},
	)
	oauthSrv := oauth.NewServer(nil, http.DefaultClient, "https://nazobu.example.com", false)
	mux.HandleFunc("POST /oauth/token", oauthSrv.HandleToken)
	ts := httptest.NewServer(newRootHandler(mux))
	t.Cleanup(ts.Close)
	return ts
}

// protoOfSize は、どのメッセージ型でも未知フィールドとして受理される size バイトほどの proto を作る。
func protoOfSize(size int) []byte {
	return protowire.AppendBytes(protowire.AppendTag(nil, 1000, protowire.BytesType), make([]byte, size))
}

func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func postRPC(t *testing.T, ts *httptest.Server, procedure, encoding string, body []byte) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+procedure, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/proto")
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatalf("status=%d: %v", res.StatusCode, err)
	}
	return payload.Code
}

func TestRPCMessageLimit(t *testing.T) {
	ts := newRequestLimitTestServer(t)

	small := protoOfSize(1 << 10)
	bomb := gzipBytes(t, protoOfSize(16<<20))
	if len(bomb) >= maxRPCMessageBytes {
		t.Fatalf("圧縮後のサイズだけで拒否されてしまい、展開後の上限を確かめられない: %d", len(bomb))
	}

	for _, procedure := range []string{
		nazobuv1connect.UserServiceGetMeProcedure,
		nazobuv1connect.MyPageServiceListMyUpcomingTicketsProcedure,
		nazobuv1connect.EventServiceListEventsProcedure,
		nazobuv1connect.TicketServiceListTicketsProcedure,
	} {
		for _, tt := range []struct {
			name     string
			encoding string
			body     []byte
			want     connect.Code
		}{
			{"小さい非圧縮", "", small, connect.CodeUnimplemented},
			{"小さい gzip", "gzip", gzipBytes(t, small), connect.CodeUnimplemented},
			{"上限超えの非圧縮", "", protoOfSize(maxRPCMessageBytes), connect.CodeResourceExhausted},
			{"展開すると上限を超える gzip", "gzip", bomb, connect.CodeResourceExhausted},
		} {
			t.Run(procedure+"/"+tt.name, func(t *testing.T) {
				if got := postRPC(t, ts, procedure, tt.encoding, tt.body); got != tt.want.String() {
					t.Fatalf("code = %q, want %q", got, tt.want)
				}
			})
		}
	}
}

// 入力欄をすべて上限まで埋め、参加者を 200 人にした登録でも通ること。
func TestRPCMessageLimitAllowsLargestTicket(t *testing.T) {
	ts := newRequestLimitTestServer(t)
	participants := make([]string, 200)
	for i := range participants {
		participants[i] = id.New()
	}
	msg := &nazobuv1.CreateTicketWithEventRequest{
		EventTitle:         strings.Repeat("😀", eventTitleMaxLen),
		EventUrl:           strings.Repeat("u", eventURLMaxLen),
		EventCatchphrase:   strings.Repeat("😀", eventCatchphraseMaxLen),
		MeetingPlace:       strings.Repeat("😀", meetingPlaceMaxLen),
		Memo:               strings.Repeat("😀", ticketMemoMaxChars),
		ParticipantUserIds: participants,
	}
	// web は JSON で送る。
	for name, opts := range map[string][]connect.ClientOption{
		"JSON":      {connect.WithProtoJSON()},
		"JSON+gzip": {connect.WithProtoJSON(), connect.WithSendGzip()},
	} {
		t.Run(name, func(t *testing.T) {
			client := nazobuv1connect.NewTicketServiceClient(ts.Client(), ts.URL, opts...)
			_, err := client.CreateTicketWithEvent(context.Background(), connect.NewRequest(msg))
			if got := connect.CodeOf(err); got != connect.CodeUnimplemented {
				t.Fatalf("code = %v, want %v: %v", got, connect.CodeUnimplemented, err)
			}
		})
	}
}

func TestRequestBodyLimit(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	mux := http.NewServeMux()
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	})
	h := newRootHandler(mux)

	for _, tt := range []struct {
		size int
		want int
	}{
		{maxRequestBodyBytes, http.StatusOK},
		{maxRequestBodyBytes + 1, http.StatusRequestEntityTooLarge},
	} {
		logs.Reset()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/echo", bytes.NewReader(make([]byte, tt.size))))
		if rec.Code != tt.want {
			t.Errorf("%d バイト: status = %d, want %d", tt.size, rec.Code, tt.want)
		}
		// 上限を被せても、アクセスログに経路が残ること。
		var record map[string]any
		if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
			t.Fatalf("invalid log: %v", err)
		}
		if record["route"] != "POST /echo" || record["status"] != float64(tt.want) {
			t.Errorf("unexpected record: %v", record)
		}
	}
}

func TestRequestBodyLimitOAuthToken(t *testing.T) {
	ts := newRequestLimitTestServer(t)
	for _, tt := range []struct {
		name string
		pad  int
		want string
	}{
		{"通常のフォーム", 1 << 10, "unsupported_grant_type"},
		{"上限超え", maxRequestBodyBytes, "invalid_request"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			res, err := ts.Client().PostForm(ts.URL+"/oauth/token", url.Values{
				"grant_type": {"test"},
				"pad":        {strings.Repeat("a", tt.pad)},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			var payload struct {
				Error string `json:"error"`
			}
			if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload.Error != tt.want {
				t.Fatalf("error = %q, want %q", payload.Error, tt.want)
			}
		})
	}
}
