package recruit

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/aruma256/nazobu/backend/internal/discord"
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

// buttons は「ラベル=custom_id」の一覧を返す。
func (r testResponse) buttons() []string {
	var result []string
	for _, row := range r.Data.Components {
		for _, b := range row.Components {
			result = append(result, b.Label+"="+b.CustomID)
		}
	}
	return result
}

type postedCard struct {
	channelID, content string
	buttons            []discord.Button
}

func (c postedCard) customID() string { return c.buttons[0].CustomID }

type fakePoster struct {
	unconfigured bool
	err          error
	posted       []postedCard
	deleted      []string
}

func (p *fakePoster) MessageConfigured(string) bool { return !p.unconfigured }

func (p *fakePoster) SendMessageWithButtons(_ context.Context, channelID, content string, buttons ...discord.Button) (string, error) {
	if p.err != nil {
		return "", p.err
	}
	p.posted = append(p.posted, postedCard{channelID, content, buttons})
	return fmt.Sprintf("message-%d", len(p.posted)), nil
}

func (p *fakePoster) DeleteMessage(_ context.Context, channelID, messageID string) error {
	if p.err != nil {
		return p.err
	}
	p.deleted = append(p.deleted, channelID+"/"+messageID)
	return nil
}

func (p *fakePoster) MessageURL(channelID, messageID string) string {
	return "https://example.com/" + channelID + "/" + messageID
}

type testEndpoint struct {
	handler    *Handler
	privateKey ed25519.PrivateKey
	poster     *fakePoster
}

func newTestEndpoint(t *testing.T, db *sql.DB) testEndpoint {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	poster := &fakePoster{}
	return testEndpoint{handler: NewHandler(db, publicKey, poster, "recruit-channel"), privateKey: privateKey, poster: poster}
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

// recruit は募集を作り、専用チャンネルに投稿されたカードを返す。
func (e testEndpoint) recruit(t *testing.T, userID, message string) postedCard {
	t.Helper()
	before := len(e.poster.posted)
	response := e.send(t, commandBody(userID, message))
	if response.Type != 4 || response.Data.Flags != 64 {
		t.Fatalf("実行した本人だけに見える応答ではない: %+v", response)
	}
	if len(e.poster.posted) != before+1 {
		t.Fatalf("投稿数 = %d, want 1: %+v", len(e.poster.posted)-before, response)
	}
	return e.poster.posted[before]
}

func commandBody(userID, message string) string {
	encoded, _ := json.Marshal(message)
	return fmt.Sprintf(`{"type":2,"guild_id":"9","member":{"user":{"id":%q}},"data":{"id":"5","name":"joinus","type":1,"options":[{"name":"メッセージ","type":3,"value":%s}]}}`, userID, encoded)
}

func buttonBody(userID, customID string) string {
	return fmt.Sprintf(`{"type":3,"guild_id":"9","member":{"user":{"id":%q}},"channel_id":"8","data":{"component_type":2,"custom_id":%q},"message":{"id":"7"}}`, userID, customID)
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
		"空のメッセージ":   commandBody("1", " \n "),
		"長すぎるメッセージ": commandBody("1", strings.Repeat("謎", messageOptionMaxRunes+1)),
		"知らないコマンド":  `{"type":2,"member":{"user":{"id":"1"}},"data":{"name":"other"}}`,
		"知らないボタン":   buttonBody("1", "other:1"),
		"壊れた削除ボタン":  buttonBody("1", confirmDeleteCustomIDPrefix+"x"),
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

	response := e.send(t, commandBody("100", "  @everyone 東京ミステリーサーカス\n1/10 14時  "))
	if want := "募集を投稿しました: https://example.com/recruit-channel/message-1"; response.Type != 4 || response.Data.Flags != 64 || response.Data.Content != want {
		t.Errorf("response = %+v, want 本人だけに %q", response, want)
	}
	if len(e.poster.posted) != 1 {
		t.Fatalf("posted = %+v", e.poster.posted)
	}
	card := e.poster.posted[0]
	if want := "📣 @everyone 東京ミステリーサーカス\n1/10 14時\n募集: <@100>\n\n参加 0人"; card.content != want {
		t.Errorf("content = %q, want %q", card.content, want)
	}
	if card.channelID != "recruit-channel" || len(card.buttons) != 2 || card.buttons[0].Label != "参加" || card.buttons[1].Label != "削除" {
		t.Errorf("card = %+v", card)
	}
	customID := card.customID()
	wantButtons := []string{"参加=" + customID, "削除=" + card.buttons[1].CustomID}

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
		if got.Data.AllowedMentions.Parse == nil || len(got.Data.AllowedMentions.Parse) != 0 || len(got.Data.AllowedMentions.Users) != 0 {
			t.Errorf("%s: メンション通知が抑止されていない: %+v", step.name, got.Data.AllowedMentions)
		}
		if !slices.Equal(got.buttons(), wantButtons) {
			t.Errorf("%s: ボタンが変わった: %v", step.name, got.buttons())
		}
	}

	t.Run("別の募集には影響しない", func(t *testing.T) {
		other := e.recruit(t, "100", "別の公演")
		if got := e.send(t, buttonBody("300", other.customID())); !strings.HasSuffix(got.Data.Content, "参加 1人\n<@300>") {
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
		e.recruit(t, "1", "公演A").customID(),
		e.recruit(t, "1", "公演B").customID(),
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
	customID := e.recruit(t, "1", "公演").customID()
	_ = db.Close()

	for name, body := range map[string]string{"募集": commandBody("1", "公演"), "参加": buttonBody("1", customID),
		"削除": buttonBody("1", strings.Replace(customID, joinCustomIDPrefix, deleteCustomIDPrefix, 1)),
	} {
		if got := e.send(t, body); got.Type != 4 || got.Data.Flags != 64 || got.Data.Content != failureMessage {
			t.Errorf("%s: 失敗が本人に伝わらない: %+v", name, got)
		}
	}
}

func TestIntegrationPostFailure(t *testing.T) {
	db := testdb.Open(t)
	e := newTestEndpoint(t, db)
	for name, poster := range map[string]*fakePoster{
		"投稿先が未設定": {unconfigured: true},
		"投稿に失敗":   {err: errors.New("403")},
	} {
		t.Run(name, func(t *testing.T) {
			e.handler.poster = poster
			if got := e.send(t, commandBody("1", "公演")); got.Type != 4 || got.Data.Flags != 64 || !strings.Contains(got.Data.Content, "チャンネル") {
				t.Errorf("失敗の理由が本人に伝わらない: %+v", got)
			}
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM recruitments").Scan(&count); err != nil || count != 0 {
				t.Errorf("投稿されていない募集が残った: %d, %v", count, err)
			}
		})
	}
}

func TestIntegrationDelete(t *testing.T) {
	db := testdb.Open(t)
	e := newTestEndpoint(t, db)
	card := e.recruit(t, "100", "公演")
	kept := e.recruit(t, "100", "残す公演")
	e.send(t, buttonBody("200", card.customID()))
	e.send(t, buttonBody("200", kept.customID()))
	deleteID := card.buttons[1].CustomID
	count := func(table string) (n int) {
		t.Helper()
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	confirm := e.send(t, buttonBody("100", deleteID))
	if confirm.Type != 4 || confirm.Data.Flags != 64 || len(confirm.buttons()) != 1 {
		t.Fatalf("本人だけに見える確認ではない: %+v", confirm)
	}
	confirmID := confirm.Data.Components[0].Components[0].CustomID
	if len(confirmID) > 100 {
		t.Errorf("custom_id が Discord の上限 100 文字を超えている: %d", len(confirmID))
	}

	for _, customID := range []string{deleteID, confirmID} {
		if got := e.send(t, buttonBody("200", customID)); got.Type != 4 || got.Data.Flags != 64 || got.Data.Content != notOwnerMessage || len(got.buttons()) != 0 {
			t.Errorf("募集した人以外の操作を断っていない: %+v", got)
		}
	}
	e.poster.err = errors.New("500")
	if got := e.send(t, buttonBody("100", confirmID)); got.Data.Content != failureMessage {
		t.Errorf("カードを消せなかったことが伝わらない: %+v", got)
	}
	e.poster.err = nil
	if len(e.poster.deleted) != 0 || count("recruitments") != 2 || count("recruitment_participants") != 2 {
		t.Fatal("確認の完了前に消えている")
	}

	// 確認メッセージ自体も書き換え、ボタンを消す。
	if got := e.send(t, buttonBody("100", confirmID)); got.Type != 7 || got.Data.Content != "募集を削除しました。" || got.Data.Components == nil || len(got.Data.Components) != 0 {
		t.Errorf("response = %+v", got)
	}
	if !slices.Equal(e.poster.deleted, []string{"8/7"}) {
		t.Errorf("deleted = %v, want 押されたカード", e.poster.deleted)
	}
	if count("recruitments") != 1 || count("recruitment_participants") != 1 {
		t.Error("対象の募集だけが消えていない")
	}

	for name, customID := range map[string]string{"再度の確定": confirmID, "再度の削除": deleteID, "削除後の参加": card.customID()} {
		if got := e.send(t, buttonBody("100", customID)); got.Data.Content != notFoundMessage {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestConfirmDeleteCustomIDLength(t *testing.T) {
	const maxSnowflake = "18446744073709551615"
	customID := confirmDeleteCustomIDPrefix + strings.Join([]string{id.New(), maxSnowflake, maxSnowflake}, ":")
	if len(customID) > 100 {
		t.Errorf("custom_id が最長で %d 文字になり、Discord の上限 100 文字を超える", len(customID))
	}
}
