package recruit

import (
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

type testResponse struct {
	Type int `json:"type"`
	Data struct {
		Content         string `json:"content"`
		Flags           int    `json:"flags"`
		AllowedMentions struct {
			Parse []string `json:"parse"`
			Users []string `json:"users"`
		} `json:"allowed_mentions"`
		Components []struct {
			Components []struct {
				Label    string `json:"label"`
				CustomID string `json:"custom_id"`
			} `json:"components"`
		} `json:"components"`
	} `json:"data"`
}

func (r testResponse) customID(t *testing.T) string {
	t.Helper()
	if len(r.Data.Components) != 1 || len(r.Data.Components[0].Components) != 1 {
		t.Fatalf("ボタンが 1 つではない: %+v", r)
	}
	return r.Data.Components[0].Components[0].CustomID
}

type testEndpoint struct {
	handler    *Handler
	privateKey ed25519.PrivateKey
}

func newTestEndpoint(t *testing.T, db *sql.DB) testEndpoint {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return testEndpoint{handler: NewHandler(db, publicKey), privateKey: privateKey}
}

func (e testEndpoint) request(body string) *http.Request {
	const timestamp = "1766656800"
	r := httptest.NewRequest(http.MethodPost, "/discord/interactions", strings.NewReader(body))
	r.Header.Set("X-Signature-Timestamp", timestamp)
	r.Header.Set("X-Signature-Ed25519", hex.EncodeToString(ed25519.Sign(e.privateKey, []byte(timestamp+body))))
	return r
}

func (e testEndpoint) send(t *testing.T, body string) testResponse {
	t.Helper()
	w := httptest.NewRecorder()
	e.handler.ServeHTTP(w, e.request(body))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, Content-Type = %q", w.Code, w.Header().Get("Content-Type"))
	}
	var response testResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	return response
}

func commandBody(userID, title string) string {
	encoded, _ := json.Marshal(title)
	return fmt.Sprintf(`{"type":2,"guild_id":"9","member":{"user":{"id":%q}},"data":{"id":"5","name":"joinus","type":1,"options":[{"name":"公演名","type":3,"value":%s}]}}`, userID, encoded)
}

func buttonBody(userID, customID string) string {
	return fmt.Sprintf(`{"type":3,"guild_id":"9","member":{"user":{"id":%q}},"data":{"component_type":2,"custom_id":%q},"message":{"id":"7"}}`, userID, customID)
}

func TestSignatureAndPing(t *testing.T) {
	e := newTestEndpoint(t, nil)
	const ping = `{"type":1}`

	if got := e.send(t, ping); got.Type != 1 {
		t.Errorf("PING への応答 type = %d, want 1", got.Type)
	}

	for name, modify := range map[string]func(*http.Request){
		"署名なし":      func(r *http.Request) { r.Header.Del("X-Signature-Ed25519") },
		"hex でない署名": func(r *http.Request) { r.Header.Set("X-Signature-Ed25519", "zz") },
		"短い署名":      func(r *http.Request) { r.Header.Set("X-Signature-Ed25519", "00") },
		"別の署名":      func(r *http.Request) { r.Header.Set("X-Signature-Ed25519", strings.Repeat("00", 64)) },
		"時刻なし":      func(r *http.Request) { r.Header.Del("X-Signature-Timestamp") },
		"時刻の改ざん":    func(r *http.Request) { r.Header.Set("X-Signature-Timestamp", "1") },
		"本文の改ざん": func(r *http.Request) {
			r.Body = http.NoBody
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.request(ping)
			modify(r)
			w := httptest.NewRecorder()
			e.handler.ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", w.Code)
			}
		})
	}

	t.Run("大きすぎる本文は拒否する", func(t *testing.T) {
		w := httptest.NewRecorder()
		e.handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(make([]byte, maxBodyBytes+1))))
		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", w.Code)
		}
	})
}

// DB に触れる前に本人だけへ返すケース。
func TestInvalidInteractions(t *testing.T) {
	e := newTestEndpoint(t, nil)
	for name, body := range map[string]string{
		"空の公演名":     commandBody("1", " \n "),
		"長すぎる公演名":   commandBody("1", strings.Repeat("謎", titleMaxRunes+1)),
		"知らないコマンド":  `{"type":2,"member":{"user":{"id":"1"}},"data":{"name":"other"}}`,
		"知らないボタン":   buttonBody("1", "other:1"),
		"DM からの操作":  `{"type":2,"user":{"id":"1"},"data":{"name":"joinus"}}`,
		"知らない種別の操作": `{"type":5,"member":{"user":{"id":"1"}},"data":{"custom_id":"x"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := e.send(t, body); got.Type != 4 || got.Data.Flags != 64 || got.Data.Content == "" {
				t.Errorf("本人だけに見えるメッセージではない: %+v", got)
			}
		})
	}
}

func TestIntegrationRecruit(t *testing.T) {
	db := testdb.Open(t)
	e := newTestEndpoint(t, db)

	card := e.send(t, commandBody("100", "  @everyone 東京\nミステリーサーカス  "))
	if card.Type != 4 || card.Data.Flags != 0 {
		t.Errorf("全員に見える新規メッセージではない: %+v", card)
	}
	if want := "📣 @everyone 東京 ミステリーサーカス\n募集: <@100>\n\n参加 0人"; card.Data.Content != want {
		t.Errorf("content = %q, want %q", card.Data.Content, want)
	}
	if card.Data.AllowedMentions.Parse == nil || len(card.Data.AllowedMentions.Parse) != 0 || len(card.Data.AllowedMentions.Users) != 0 {
		t.Errorf("メンション通知が抑止されていない: %+v", card.Data.AllowedMentions)
	}
	if label := card.Data.Components[0].Components[0].Label; label != "参加" {
		t.Errorf("label = %q", label)
	}
	customID := card.customID(t)

	for _, step := range []struct{ name, user, want string }{
		{"参加", "200", "参加 1人\n<@200>"},
		{"募集した本人も参加できる", "100", "参加 2人\n<@200> <@100>"},
		{"もう一度押すと取り消し", "200", "参加 1人\n<@100>"},
		{"入り直すと最後尾", "200", "参加 2人\n<@100> <@200>"},
	} {
		got := e.send(t, buttonBody(step.user, customID))
		if got.Type != 7 || !strings.HasSuffix(got.Data.Content, "\n\n"+step.want) {
			t.Errorf("%s: type = %d, content = %q", step.name, got.Type, got.Data.Content)
		}
		if got.customID(t) != customID {
			t.Errorf("%s: custom_id が変わった", step.name)
		}
	}

	t.Run("別の募集には影響しない", func(t *testing.T) {
		other := e.send(t, commandBody("100", "別の公演"))
		if got := e.send(t, buttonBody("300", other.customID(t))); !strings.HasSuffix(got.Data.Content, "参加 1人\n<@300>") {
			t.Errorf("content = %q", got.Data.Content)
		}
	})

	t.Run("存在しない募集", func(t *testing.T) {
		if got := e.send(t, buttonBody("200", joinCustomIDPrefix+id.New())); got.Type != 4 || got.Data.Flags != 64 {
			t.Errorf("本人だけに見えるメッセージではない: %+v", got)
		}
	})
}

func TestIntegrationSimultaneousJoin(t *testing.T) {
	db := testdb.Open(t)
	e := newTestEndpoint(t, db)
	const users = 20
	// 空の募集を複数並べ、募集をまたいだロックの競合も起きないことを確かめる。
	customIDs := []string{
		e.send(t, commandBody("1", "公演A")).customID(t),
		e.send(t, commandBody("1", "公演B")).customID(t),
	}

	countPattern := regexp.MustCompile(`参加 (\d+)人`)
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for _, customID := range customIDs {
		for i := range users {
			wg.Go(func() {
				w := httptest.NewRecorder()
				e.handler.ServeHTTP(w, e.request(buttonBody(fmt.Sprint(1000+i), customID)))
				mu.Lock()
				defer mu.Unlock()
				if m := countPattern.FindStringSubmatch(w.Body.String()); m != nil {
					seen[customID+m[1]]++
				}
			})
		}
	}
	wg.Wait()

	// 直列化されていれば 1〜20 人の表示がちょうど 1 回ずつ現れる。
	for _, customID := range customIDs {
		for n := 1; n <= users; n++ {
			if got := seen[customID+fmt.Sprint(n)]; got != 1 {
				t.Errorf("%d人の表示が %d 回", n, got)
			}
		}
	}
}

func TestIntegrationDatabaseFailure(t *testing.T) {
	db := testdb.Open(t)
	e := newTestEndpoint(t, db)
	customID := e.send(t, commandBody("1", "公演")).customID(t)
	_ = db.Close()

	for name, body := range map[string]string{"募集": commandBody("1", "公演"), "参加": buttonBody("1", customID)} {
		if got := e.send(t, body); got.Type != 4 || got.Data.Flags != 64 || got.Data.Content != failureMessage {
			t.Errorf("%s: 失敗が本人に伝わらない: %+v", name, got)
		}
	}
}
