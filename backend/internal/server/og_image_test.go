package server

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestIsAllowedOGHost(t *testing.T) {
	cases := []struct {
		name string
		host string
		want bool
	}{
		{"allowlist 内（小文字）", "realdgame.jp", true},
		{"allowlist 内（大文字混在）は case-insensitive で許可", "RealDGame.jp", true},
		{"allowlist 内（ポート付き）も許可", "escape.id:443", true},
		{"allowlist 内（www 付きサブドメイン）", "www.scrapmagazine.com", true},
		{"allowlist 外", "evil.example.com", false},
		{"空文字", "", false},
		{"サブドメインは別ホスト扱いで不許可", "sub.realdgame.jp", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isAllowedOGHost(c.host); got != c.want {
				t.Errorf("isAllowedOGHost(%q) = %v, want %v", c.host, got, c.want)
			}
		})
	}
}

func TestExtractOGTags_Image(t *testing.T) {
	cases := []struct {
		name string
		html string
		want string
	}{
		{
			name: "property=og:image を拾う",
			html: `<html><head><meta property="og:image" content="https://example.com/a.png"></head><body></body></html>`,
			want: "https://example.com/a.png",
		},
		{
			name: "name=og:image でも拾う（Discord 等が出力するパターン）",
			html: `<html><head><meta name="og:image" content="https://example.com/b.png"></head></html>`,
			want: "https://example.com/b.png",
		},
		{
			name: "property の比較は case-insensitive",
			html: `<html><head><meta property="OG:Image" content="https://example.com/c.png"></head></html>`,
			want: "https://example.com/c.png",
		},
		{
			name: "og:image が無ければ空文字",
			html: `<html><head><meta property="og:title" content="t"></head></html>`,
			want: "",
		},
		{
			name: "<body> に入った時点で打ち切り",
			html: `<html><head></head><body><meta property="og:image" content="https://example.com/d.png"></body></html>`,
			want: "",
		},
		{
			name: "self-closing でも拾える",
			html: `<html><head><meta property="og:image" content="https://example.com/e.png"/></head></html>`,
			want: "https://example.com/e.png",
		},
		{
			name: "content が空なら拾わない",
			html: `<html><head><meta property="og:image" content=""></head></html>`,
			want: "",
		},
		{
			name: "属性無しの meta は無視",
			html: `<html><head><meta></head></html>`,
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := extractOGTags(strings.NewReader(c.html)).Image
			if got != c.want {
				t.Errorf("extractOGTags(...).Image = %q, want %q", got, c.want)
			}
		})
	}
}

func TestExtractOGTags_Description(t *testing.T) {
	cases := []struct {
		name string
		html string
		want string
	}{
		{
			name: "property=og:description を拾う",
			html: `<html><head><meta property="og:description" content="ある夜の脱出"></head><body></body></html>`,
			want: "ある夜の脱出",
		},
		{
			name: "前後空白は trim する",
			html: `<html><head><meta property="og:description" content="  脱出  "></head></html>`,
			want: "脱出",
		},
		{
			name: "og:description が無ければ空文字",
			html: `<html><head><meta property="og:title" content="t"></head></html>`,
			want: "",
		},
		{
			name: "og:image と同居していても両方拾える",
			html: `<html><head><meta property="og:image" content="https://example.com/a.png"><meta property="og:description" content="さあ脱出だ"></head></html>`,
			want: "さあ脱出だ",
		},
		{
			name: "<body> に入った時点で打ち切り",
			html: `<html><head></head><body><meta property="og:description" content="無視されるはず"></body></html>`,
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := extractOGTags(strings.NewReader(c.html)).Description
			if got != c.want {
				t.Errorf("extractOGTags(...).Description = %q, want %q", got, c.want)
			}
		})
	}
}

type stubPage struct {
	status      int
	contentType string
	location    string
	body        string
}

func ogClient(pages map[string]stubPage, requested *[]string) *http.Client {
	return &http.Client{Transport: stubTransport(func(r *http.Request) (*http.Response, error) {
		*requested = append(*requested, r.URL.String())
		page, ok := pages[r.URL.String()]
		if !ok {
			page = stubPage{status: http.StatusNotFound}
		}
		return &http.Response{
			StatusCode: page.status,
			Header:     http.Header{"Content-Type": {page.contentType}, "Location": {page.location}},
			Body:       io.NopCloser(strings.NewReader(page.body)),
			Request:    r,
		}, nil
	})}
}

func TestFetchOGTags(t *testing.T) {
	const eventURL = "https://realdgame.jp/event"
	const tags = `<meta property="og:image" content="/img/x.png"><meta property="og:description" content="ある夜の脱出">`
	want := ogTags{Image: "https://realdgame.jp/img/x.png", Description: "ある夜の脱出"}
	html := func(body string) stubPage {
		return stubPage{status: http.StatusOK, contentType: "text/html; charset=utf-8", body: body}
	}
	imageTag := func(content string) string { return `<meta property="og:image" content="` + content + `">` }

	for _, tt := range []struct {
		name string
		page stubPage
		want ogTags
	}{
		{"画像の相対 URL は絶対 URL にする", html(tags), want},
		{"200 以外は読まない", stubPage{status: http.StatusInternalServerError, contentType: "text/html", body: tags}, ogTags{}},
		{"HTML 以外は読まない", stubPage{status: http.StatusOK, contentType: "application/json", body: tags}, ogTags{}},
		{"サイズ上限より後ろは読まない", html(strings.Repeat(" ", ogFetchMaxBodyBytes) + tags), ogTags{}},
		{"http の画像は使わない", html(imageTag("http://example.com/x.png")), ogTags{}},
		{"URL が長すぎる画像は使わない", html(imageTag("/" + strings.Repeat("a", ogImageURLMaxLen))), ogTags{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requested []string
			got := fetchOGTags(context.Background(), ogClient(map[string]stubPage{eventURL: tt.page}, &requested), eventURL)
			if got != tt.want {
				t.Errorf("fetchOGTags = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFetchOGTagsOnlyConnectsToAllowedHosts(t *testing.T) {
	const eventURL = "https://realdgame.jp/event"
	const tags = `<meta property="og:description" content="取得できた">`
	redirectTo := func(location string) map[string]stubPage {
		return map[string]stubPage{
			eventURL: {status: http.StatusFound, location: location},
			location: {status: http.StatusOK, contentType: "text/html", body: tags},
		}
	}
	for _, tt := range []struct {
		name          string
		url           string
		pages         map[string]stubPage
		wantRequested []string
		wantFetched   bool
	}{
		{"http は取得しない", "http://realdgame.jp/event", nil, nil, false},
		{"allowlist 外は取得しない", "https://192.168.1.10/", nil, nil, false},
		{"不正な URL は取得しない", "https://realdgame.jp/\x7f", nil, nil, false},
		{"allowlist 内へのリダイレクトは追う", eventURL, redirectTo("https://escape.id/event"), []string{eventURL, "https://escape.id/event"}, true},
		{"allowlist 外へのリダイレクトは追わない", eventURL, redirectTo("https://192.168.1.10/"), []string{eventURL}, false},
		{"http へのリダイレクトは追わない", eventURL, redirectTo("http://escape.id/event"), []string{eventURL}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requested []string
			got := fetchOGTags(context.Background(), ogClient(tt.pages, &requested), tt.url)
			if !slices.Equal(requested, tt.wantRequested) {
				t.Errorf("接続先 = %v, want %v", requested, tt.wantRequested)
			}
			if fetched := got.Description != ""; fetched != tt.wantFetched {
				t.Errorf("tags = %+v, want 取得 %v", got, tt.wantFetched)
			}
		})
	}
}
