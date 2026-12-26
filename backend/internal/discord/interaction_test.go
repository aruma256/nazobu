package discord

import (
	"context"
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
