package discord

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParsePublicKey(t *testing.T) {
	if key, err := ParsePublicKey(" " + strings.Repeat("ab", 32) + "\n"); err != nil || len(key) != 32 {
		t.Errorf("key = %v, err = %v", key, err)
	}
	for _, raw := range []string{"", "xyz", strings.Repeat("ab", 31)} {
		if _, err := ParsePublicKey(raw); err == nil {
			t.Errorf("ParsePublicKey(%q) がエラーにならない", raw)
		}
	}
}

func TestVerifyInteraction(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	const timestamp = "1766656800"
	const body = `{"type":1}`
	signature := hex.EncodeToString(ed25519.Sign(privateKey, []byte(timestamp+body)))

	for _, tt := range []struct {
		name, signature, timestamp, body string
		want                             bool
	}{
		{"正しい署名", signature, timestamp, body, true},
		{"署名なし", "", timestamp, body, false},
		{"hex でない署名", "zz", timestamp, body, false},
		{"短い署名", "00", timestamp, body, false},
		{"別の署名", strings.Repeat("00", ed25519.SignatureSize), timestamp, body, false},
		{"時刻なし", signature, "", body, false},
		{"時刻の改ざん", signature, "1", body, false},
		{"本文の改ざん", signature, timestamp, `{"type":2}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{}
			header.Set("X-Signature-Ed25519", tt.signature)
			header.Set("X-Signature-Timestamp", tt.timestamp)
			if got := VerifyInteraction(publicKey, header, []byte(tt.body)); got != tt.want {
				t.Errorf("VerifyInteraction = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStringOption(t *testing.T) {
	data := InteractionData{Options: []InteractionOption{
		{Name: "count", Value: float64(3)},
		{Name: "message", Value: "hello"},
	}}
	for name, want := range map[string]string{"message": "hello", "count": "", "missing": ""} {
		if got := data.StringOption(name); got != want {
			t.Errorf("StringOption(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestInteractionResponseJSON(t *testing.T) {
	const suppressed = `"allowed_mentions":{"parse":[],"users":[]}`
	button := Button{Style: ButtonStylePrimary, Label: "参加", CustomID: "id-1"}
	const row = `[{"type":1,"components":[{"type":2,"style":1,"label":"参加","custom_id":"id-1"}]}]`
	for _, tt := range []struct {
		name     string
		response InteractionResponse
		want     string
	}{
		{"PONG", PongResponse(), `{"type":1}`},
		{"本人だけに見えるメッセージ", EphemeralMessage("@everyone", button), `{"type":4,"data":{"content":"@everyone","flags":64,` + suppressed + `,"components":` + row + `}}`},
		{"メッセージの書き換え", UpdateMessage("@everyone", button), `{"type":7,"data":{"content":"@everyone",` + suppressed + `,"components":` + row + `}}`},
		{"ボタンなしの書き換えは元のボタンを消す", UpdateMessage("終了"), `{"type":7,"data":{"content":"終了",` + suppressed + `,"components":[]}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.response)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("JSON = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRegisterGuildCommand(t *testing.T) {
	var got createCommandRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 他のコマンドを消さないよう、一括上書きの PUT ではなく POST を使う。
		if r.Method != http.MethodPost || r.URL.Path != "/applications/app-1/guilds/guild-1/commands" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bot test-token" {
			t.Errorf("Authorization header が不正")
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("request JSON の decode に失敗: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	client := NewClient(server.Client(), "test-token", "guild-1", "")
	client.apiBaseURL = server.URL
	command := SingleStringOptionCommand{Name: "joinus", Description: "説明", OptionName: "メッセージ", OptionDescription: "内容", OptionMaxLength: 500}
	if err := client.RegisterGuildCommand(context.Background(), "app-1", command); err != nil {
		t.Fatal(err)
	}
	if got.Name != "joinus" || got.Type != 1 || len(got.Options) != 1 {
		t.Fatalf("payload = %+v", got)
	}
	if option := got.Options[0]; option.Type != 3 || option.Name != "メッセージ" || !option.Required || option.MaxLength != 500 {
		t.Errorf("option = %+v", option)
	}

	if err := client.RegisterGuildCommand(context.Background(), "", command); err == nil {
		t.Error("application ID が空でもエラーにならない")
	}
}
