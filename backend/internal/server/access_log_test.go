package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/aruma256/nazobu/backend/internal/auth"
	nazobuv1 "github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1"
	"github.com/aruma256/nazobu/backend/internal/gen/nazobu/v1/nazobuv1connect"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

func TestAccessLog(t *testing.T) {
	var output bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("GET /oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/nazobu.v1.TicketService/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	h := withAccessLog(mux)

	serve := func(target string) map[string]any {
		t.Helper()
		output.Reset()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
		if output.Len() == 0 {
			return nil
		}
		var record map[string]any
		if err := json.Unmarshal(output.Bytes(), &record); err != nil {
			t.Fatalf("invalid log: %v", err)
		}
		return record
	}

	if record := serve("/healthz"); record != nil {
		t.Fatalf("healthz should not be logged: %v", record)
	}

	record := serve("/oauth/authorize?code=secret&state=secret")
	if strings.Contains(output.String(), "secret") {
		t.Fatal("query leaked")
	}
	if record["route"] != "GET /oauth/authorize" || record["path"] != "/oauth/authorize" || record["status"] != float64(http.StatusFound) {
		t.Fatalf("unexpected record: %v", record)
	}

	for _, target := range []string{"/nazobu.v1.TicketService/alice", "/alice"} {
		record := serve(target)
		if strings.Contains(output.String(), "alice") {
			t.Fatalf("path leaked: %s", target)
		}
		if record["status"] != float64(http.StatusNotFound) {
			t.Fatalf("unexpected record: %v", record)
		}
	}
}

func TestAccessLogClientIP(t *testing.T) {
	for _, tt := range []struct {
		name   string
		header string
		want   any
	}{
		{"IPv4", "203.0.113.5", "203.0.113.5"},
		{"IPv6", "2001:DB8::1", "2001:db8::1"},
		{"zone は落とす", "fe80::1%secret", "fe80::1"},
		{"ヘッダー無し", "", nil},
		{"IP でない値", "secret", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
			t.Cleanup(func() { slog.SetDefault(old) })

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set("CF-Connecting-IP", tt.header)
			}
			withAccessLog(http.NewServeMux()).ServeHTTP(httptest.NewRecorder(), req)

			var record map[string]any
			if err := json.Unmarshal(output.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record["client_ip"] != tt.want {
				t.Errorf("client_ip = %v, want %v", record["client_ip"], tt.want)
			}
			if _, ok := record["user_id"]; ok {
				t.Errorf("未認証なのに user_id がある: %v", record)
			}
		})
	}
}

// Bearer 認証（MCP）はミドルウェアが WithUser で注入する。
func TestAccessLogUserIDFromInjectedUser(t *testing.T) {
	var output bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	userID := id.New()
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(_ http.ResponseWriter, r *http.Request) {
		auth.WithUser(r.Context(), &auth.User{ID: userID})
	})
	newRootHandler(mux).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", nil))

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["user_id"] != userID || record["route"] != "/mcp" {
		t.Fatalf("unexpected record: %v", record)
	}
}

func TestIntegrationAccessLogUserID(t *testing.T) {
	db := testdb.Open(t)
	userID := createTestUser(t, db, "private-display-name", auth.RoleMember)
	mux := http.NewServeMux()
	mux.Handle(nazobuv1connect.NewUserServiceHandler(newUserService(db)))

	var output bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	ts := httptest.NewServer(newRootHandler(mux))
	req := connect.NewRequest(&nazobuv1.GetMeRequest{})
	setSessionCookie(t, db, req, userID)
	_, err := nazobuv1connect.NewUserServiceClient(ts.Client(), ts.URL).GetMe(context.Background(), req)
	// ログはレスポンス送信後に書かれるので、サーバの完了を待ってから読む。
	ts.Close()
	if err != nil {
		t.Fatal(err)
	}

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["user_id"] != userID {
		t.Fatalf("user_id = %v, want %s", record["user_id"], userID)
	}
	if strings.Contains(output.String(), "private-") || strings.Contains(output.String(), req.Header().Get("Cookie")) {
		t.Fatal("private data leaked")
	}
}
