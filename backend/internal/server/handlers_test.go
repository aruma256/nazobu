package server

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/config"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

const (
	testFrontendURL     = "https://nazobu.example.com"
	testDiscordClientID = "cid"
	testDiscordUserID   = "123456789012345678"
)

type fakeDiscord struct {
	key           *rsa.PrivateKey
	tokenStatus   int
	idTokenSub    string
	exchangedForm url.Values
}

func (d *fakeDiscord) RoundTrip(r *http.Request) (*http.Response, error) {
	status := http.StatusOK
	var body any
	switch r.URL.String() {
	case "https://discord.com/.well-known/openid-configuration":
		body = map[string]any{
			"issuer":                                "https://discord.com",
			"authorization_endpoint":                "https://discord.com/oauth2/authorize",
			"token_endpoint":                        "https://discord.com/api/oauth2/token",
			"jwks_uri":                              "https://discord.com/api/oauth2/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		}
	case "https://discord.com/api/oauth2/keys":
		body = map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(d.key.N.Bytes()),
			"e": "AQAB",
		}}}
	case "https://discord.com/api/oauth2/token":
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if d.exchangedForm, err = url.ParseQuery(string(raw)); err != nil {
			return nil, err
		}
		status = d.tokenStatus
		idToken, err := d.signIDToken()
		if err != nil {
			return nil, err
		}
		body = map[string]any{"access_token": "discord-token", "token_type": "Bearer", "id_token": idToken}
	case "https://discord.com/api/users/@me":
		body = map[string]string{"id": testDiscordUserID, "username": "alice", "global_name": "Alice"}
	default:
		return nil, errors.New("想定外の接続先: " + r.URL.String())
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(encoded))),
		Request:    r,
	}, nil
}

func (d *fakeDiscord) signIDToken() (string, error) {
	claims, err := json.Marshal(map[string]any{
		"iss": "https://discord.com", "aud": testDiscordClientID, "sub": d.idTokenSub,
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, d.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func newLoginTestServer(t *testing.T, db *sql.DB) (*Server, *fakeDiscord) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	discord := &fakeDiscord{key: key, tokenStatus: http.StatusOK, idTokenSub: testDiscordUserID}
	client := &http.Client{Transport: discord}
	provider, err := auth.NewDiscordProvider(context.Background(), client)
	if err != nil {
		t.Fatalf("NewDiscordProvider: %v", err)
	}
	return &Server{
		cfg: config.Config{
			FrontendURL:  testFrontendURL,
			CookieSecure: true,
			Discord:      config.DiscordConfig{ClientID: testDiscordClientID},
		},
		db:                     db,
		discordOAuth:           auth.DiscordOAuthConfig(provider, testDiscordClientID, "csecret", testFrontendURL+"/auth/discord/callback"),
		discordIDTokenVerifier: auth.DiscordIDTokenVerifier(provider, testDiscordClientID),
		httpClient:             client,
	}, discord
}

func findCookie(res *http.Response, name string) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func assertCookieCleared(t *testing.T, res *http.Response, name string) {
	t.Helper()
	if c := findCookie(res, name); c == nil || c.MaxAge != -1 || c.Value != "" || c.Path != "/" {
		t.Errorf("%s が破棄されていない: %+v", name, c)
	}
}

func startLogin(t *testing.T, srv *Server, target string) *http.Response {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.handleDiscordLogin(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302: %s", rec.Code, rec.Body)
	}
	return rec.Result()
}

func newCallbackRequest(srv *Server, query url.Values, cookies ...*http.Cookie) *http.Request {
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, srv.httpClient)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/auth/discord/callback?"+query.Encode(), nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	return req
}

func finishLogin(t *testing.T, srv *Server, login *http.Response) *http.Response {
	t.Helper()
	query := url.Values{"state": {findCookie(login, stateCookieName).Value}, "code": {"discord-code"}}
	rec := httptest.NewRecorder()
	srv.handleDiscordCallback(rec, newCallbackRequest(srv, query, login.Cookies()...))
	return rec.Result()
}

func TestSanitizeNextPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"/", "/"},
		{"/events?id=1", "/events?id=1"},
		{"//evil.example.com/", ""},
		{"https://evil.example.com/", ""},
		{"events", ""},
		{"javascript:alert(1)", ""},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			if got := sanitizeNextPath(c.in); got != c.want {
				t.Errorf("sanitizeNextPath(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestHandleDiscordLogin(t *testing.T) {
	t.Run("client_id 未設定なら 503", func(t *testing.T) {
		rec := httptest.NewRecorder()
		(&Server{}).handleDiscordLogin(rec, httptest.NewRequest(http.MethodGet, "/auth/discord/login", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want 503", rec.Code)
		}
	})

	srv, _ := newLoginTestServer(t, nil)

	t.Run("state と PKCE を cookie に持たせて Discord の認可 URL へリダイレクト", func(t *testing.T) {
		res := startLogin(t, srv, "/auth/discord/login")
		state, pkce := findCookie(res, stateCookieName), findCookie(res, pkceCookieName)
		for name, c := range map[string]*http.Cookie{"state": state, "PKCE": pkce} {
			if c == nil || len(c.Value) < 43 {
				t.Fatalf("%s cookie = %+v, want 推測できない長さの値", name, c)
			}
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
				t.Errorf("%s cookie の属性 = %+v", name, c)
			}
		}
		if findCookie(res, nextCookieName) != nil {
			t.Error("next の指定が無いのに cookie を発行している")
		}

		loc, err := url.Parse(res.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if got := loc.Scheme + "://" + loc.Host + loc.Path; got != "https://discord.com/oauth2/authorize" {
			t.Errorf("リダイレクト先 = %q", got)
		}
		for key, want := range map[string]string{
			"response_type":         "code",
			"client_id":             testDiscordClientID,
			"redirect_uri":          testFrontendURL + "/auth/discord/callback",
			"scope":                 "openid identify",
			"state":                 state.Value,
			"code_challenge":        oauth2.S256ChallengeFromVerifier(pkce.Value),
			"code_challenge_method": "S256",
		} {
			if got := loc.Query().Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}

		again := startLogin(t, srv, "/auth/discord/login")
		if findCookie(again, stateCookieName).Value == state.Value || findCookie(again, pkceCookieName).Value == pkce.Value {
			t.Error("state / PKCE が使い回されている")
		}
	})

	t.Run("next はサイト内のパスだけ保持する", func(t *testing.T) {
		if c := findCookie(startLogin(t, srv, "/auth/discord/login?next=/tickets/abc"), nextCookieName); c == nil || c.Value != "/tickets/abc" {
			t.Errorf("next cookie = %+v, want /tickets/abc", c)
		}
		if c := findCookie(startLogin(t, srv, "/auth/discord/login?next=//evil.example.com/"), nextCookieName); c != nil {
			t.Errorf("外部へ飛ばせる next が cookie に保存された: %+v", c)
		}
	})
}

func TestHandleDiscordCallbackBadRequest(t *testing.T) {
	srv, discord := newLoginTestServer(t, nil)
	state := &http.Cookie{Name: stateCookieName, Value: "s1"}
	pkce := &http.Cookie{Name: pkceCookieName, Value: "v1"}

	for _, tt := range []struct {
		name        string
		query       url.Values
		cookies     []*http.Cookie
		wantCleared []string
	}{
		{"state cookie なし", url.Values{"state": {"s1"}, "code": {"c"}}, []*http.Cookie{pkce}, nil},
		{"state が cookie と不一致", url.Values{"state": {"tampered"}, "code": {"c"}}, []*http.Cookie{state, pkce}, nil},
		{"PKCE cookie なし", url.Values{"state": {"s1"}, "code": {"c"}}, []*http.Cookie{state}, []string{stateCookieName}},
		{"code なし", url.Values{"state": {"s1"}}, []*http.Cookie{state, pkce}, []string{stateCookieName, pkceCookieName}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			srv.handleDiscordCallback(rec, newCallbackRequest(srv, tt.query, tt.cookies...))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			for _, name := range tt.wantCleared {
				assertCookieCleared(t, rec.Result(), name)
			}
		})
	}
	if discord.exchangedForm != nil {
		t.Error("不正なリクエストなのに token を交換している")
	}
}

func TestIntegrationDiscordLogin(t *testing.T) {
	db := testdb.OpenTruncated(t)
	srv, discord := newLoginTestServer(t, db)
	registered, err := auth.RegisterUser(context.Background(), db, auth.ProviderDiscord, testDiscordUserID, auth.UserProfile{DisplayName: "仮の名前"})
	if err != nil {
		t.Fatal(err)
	}

	login := startLogin(t, srv, "/auth/discord/login?next=/tickets/abc")
	res := finishLogin(t, srv, login)
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusFound || loc != testFrontendURL+"/tickets/abc" {
		t.Fatalf("status = %d, Location = %q, want next へリダイレクト", res.StatusCode, loc)
	}
	if got, want := discord.exchangedForm.Get("code_verifier"), findCookie(login, pkceCookieName).Value; got != want {
		t.Errorf("code_verifier = %q, want %q", got, want)
	}
	if got := discord.exchangedForm.Get("code"); got != "discord-code" {
		t.Errorf("code = %q", got)
	}
	for _, name := range []string{stateCookieName, pkceCookieName, nextCookieName} {
		assertCookieCleared(t, res, name)
	}

	session := findCookie(res, auth.SessionCookieName)
	if session == nil {
		t.Fatal("session cookie が発行されていない")
	}
	if !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode || session.MaxAge != int(auth.SessionTTL.Seconds()) {
		t.Errorf("session cookie の属性 = %+v", session)
	}
	user, err := auth.LookupOrExpireSession(context.Background(), db, session.Value)
	if err != nil {
		t.Fatalf("発行された session が使えない: %v", err)
	}
	if user.ID != registered.ID || user.DisplayName != "Alice" {
		t.Errorf("user = %+v, want 登録済みユーザーに Discord の表示名を反映", user)
	}

	withoutNext := finishLogin(t, srv, startLogin(t, srv, "/auth/discord/login"))
	if loc := withoutNext.Header.Get("Location"); loc != testFrontendURL {
		t.Errorf("next なしの Location = %q, want %q", loc, testFrontendURL)
	}

	logoutReq := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	logoutReq.AddCookie(session)
	rec := httptest.NewRecorder()
	srv.handleLogout(rec, logoutReq)
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || loc != testFrontendURL+"/login" {
		t.Errorf("ログアウト = %d, Location = %q", rec.Code, loc)
	}
	assertCookieCleared(t, rec.Result(), auth.SessionCookieName)
	if _, err := auth.LookupOrExpireSession(context.Background(), db, session.Value); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("ログアウト後の session の err = %v, want ErrNoSession", err)
	}
}

func TestIntegrationDiscordLoginOverHTTP(t *testing.T) {
	db := testdb.OpenTruncated(t)
	srv, _ := newLoginTestServer(t, db)
	srv.cfg.CookieSecure = false
	if _, err := auth.RegisterUser(context.Background(), db, auth.ProviderDiscord, testDiscordUserID, auth.UserProfile{DisplayName: "alice"}); err != nil {
		t.Fatal(err)
	}

	login := startLogin(t, srv, "/auth/discord/login?next=/tickets/abc")
	callback := finishLogin(t, srv, login)
	if findCookie(callback, auth.SessionCookieName) == nil {
		t.Fatal("session cookie が発行されていない")
	}
	for _, c := range append(login.Cookies(), callback.Cookies()...) {
		if c.Secure {
			t.Errorf("COOKIE_SECURE が無効なのに %s に Secure が付いている", c.Name)
		}
	}
}

func TestIntegrationDiscordLoginRejected(t *testing.T) {
	db := testdb.OpenTruncated(t)
	srv, discord := newLoginTestServer(t, db)

	unregistered := finishLogin(t, srv, startLogin(t, srv, "/auth/discord/login?next=/tickets/abc"))
	if loc := unregistered.Header.Get("Location"); loc != testFrontendURL+"/login?error=not_registered" {
		t.Errorf("未登録ユーザーの Location = %q", loc)
	}
	assertCookieCleared(t, unregistered, nextCookieName)

	if _, err := auth.RegisterUser(context.Background(), db, auth.ProviderDiscord, testDiscordUserID, auth.UserProfile{DisplayName: "alice"}); err != nil {
		t.Fatal(err)
	}
	discord.tokenStatus = http.StatusBadRequest
	exchangeFailed := finishLogin(t, srv, startLogin(t, srv, "/auth/discord/login"))
	discord.tokenStatus = http.StatusOK
	discord.idTokenSub = "999"
	otherUsersToken := finishLogin(t, srv, startLogin(t, srv, "/auth/discord/login"))

	for name, res := range map[string]*http.Response{"token の交換に失敗": exchangeFailed, "ID token が別人のもの": otherUsersToken} {
		if res.StatusCode != http.StatusBadGateway {
			t.Errorf("%s: status = %d, want 502", name, res.StatusCode)
		}
	}
	for _, res := range []*http.Response{unregistered, exchangeFailed, otherUsersToken} {
		if c := findCookie(res, auth.SessionCookieName); c != nil {
			t.Errorf("拒否したのに session cookie を発行した: %+v", c)
		}
	}
	if n := countRows(t, db, "sessions"); n != 0 {
		t.Errorf("sessions = %d 件, want 0", n)
	}
}

func TestIntegrationDiscordCallbackIgnoresTamperedNextCookie(t *testing.T) {
	db := testdb.OpenTruncated(t)
	srv, _ := newLoginTestServer(t, db)
	if _, err := auth.RegisterUser(context.Background(), db, auth.ProviderDiscord, testDiscordUserID, auth.UserProfile{DisplayName: "alice"}); err != nil {
		t.Fatal(err)
	}
	login := startLogin(t, srv, "/auth/discord/login")
	login.Header.Add("Set-Cookie", nextCookieName+"=@evil.example.com/")

	if loc := finishLogin(t, srv, login).Header.Get("Location"); loc != testFrontendURL {
		t.Errorf("Location = %q, want %q", loc, testFrontendURL)
	}
}
