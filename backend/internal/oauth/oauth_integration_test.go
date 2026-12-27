package oauth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aruma256/nazobu/backend/internal/auth"
	"github.com/aruma256/nazobu/backend/internal/gen/queries"
	"github.com/aruma256/nazobu/backend/internal/id"
	"github.com/aruma256/nazobu/backend/internal/testdb"
)

const (
	testClientID    = "https://claude.ai/oauth/test-client-metadata"
	testRedirectURI = "http://127.0.0.1:3118/callback"
	testWebRedirect = "https://claude.ai/api/mcp/auth_callback"
	testClientName  = "Test Claude"
	testUserName    = "oauth-test-user"
)

func cimdHTTPClient() *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != testClientID {
			return nil, errors.New("想定外の取得先: " + r.URL.String())
		}
		body, err := json.Marshal(ClientMetadata{
			ClientID:     testClientID,
			ClientName:   testClientName,
			RedirectURIs: []string{"http://127.0.0.1/callback", testWebRedirect},
		})
		if err != nil {
			return nil, err
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(string(body))),
			Request:    r,
		}, nil
	})}
}

type flowEnv struct {
	srv          *Server
	mux          *http.ServeMux
	db           *sql.DB
	sessionToken string
	userID       string
}

func newFlowEnv(t *testing.T) *flowEnv {
	t.Helper()
	db := testdb.Open(t)
	ctx := context.Background()

	userID := id.New()
	if err := queries.New(db).CreateUser(ctx, queries.CreateUserParams{ID: userID, DisplayName: testUserName, Now: time.Now()}); err != nil {
		t.Fatalf("user 作成に失敗: %v", err)
	}
	sessionToken, err := auth.CreateSession(ctx, db, userID)
	if err != nil {
		t.Fatalf("session 作成に失敗: %v", err)
	}

	srv := NewServer(db, cimdHTTPClient(), testBaseURL, false)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/authorize", srv.HandleAuthorizeGet)
	mux.HandleFunc("POST /oauth/authorize", srv.HandleAuthorizePost)
	mux.HandleFunc("POST /oauth/token", srv.HandleToken)
	return &flowEnv{srv: srv, mux: mux, db: db, sessionToken: sessionToken, userID: userID}
}

func (e *flowEnv) countRows(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func modified(base url.Values, over map[string]string) url.Values {
	v := url.Values{}
	for key, values := range base {
		v[key] = values
	}
	for key, value := range over {
		if value == "" {
			v.Del(key)
		} else {
			v.Set(key, value)
		}
	}
	return v
}

func authorizeQuery(over map[string]string) url.Values {
	return modified(url.Values{
		"response_type":         {"code"},
		"client_id":             {testClientID},
		"redirect_uri":          {testRedirectURI},
		"scope":                 {ScopeRead},
		"state":                 {"state-1"},
		"code_challenge":        {testChallenge(testVerifier)},
		"code_challenge_method": {"S256"},
		"resource":              {testBaseURL + "/mcp"},
	}, over)
}

func (e *flowEnv) getAuthorize(query url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+query.Encode(), nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: e.sessionToken})
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *flowEnv) issueCSRF(t *testing.T) string {
	t.Helper()
	rec := e.getAuthorize(authorizeQuery(nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("同意画面 = %d, body: %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == consentCSRFCookieName {
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				t.Errorf("CSRF cookie の属性 = %+v", c)
			}
			return c.Value
		}
	}
	t.Fatal("CSRF cookie が発行されていない")
	return ""
}

func consentForm(csrf string, over map[string]string) url.Values {
	return modified(url.Values{
		"client_id":      {testClientID},
		"redirect_uri":   {testRedirectURI},
		"scope":          {ScopeRead},
		"state":          {"state-1"},
		"code_challenge": {testChallenge(testVerifier)},
		"csrf_token":     {csrf},
		"action":         {"approve"},
	}, over)
}

func newFormRequest(path string, form url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func (e *flowEnv) postConsent(form url.Values, csrfCookie string) *httptest.ResponseRecorder {
	req := newFormRequest("/oauth/authorize", form)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: e.sessionToken})
	if csrfCookie != "" {
		req.AddCookie(&http.Cookie{Name: consentCSRFCookieName, Value: csrfCookie})
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func redirectQuery(t *testing.T, rec *httptest.ResponseRecorder) url.Values {
	t.Helper()
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302, body: %s", rec.Code, rec.Body)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("Location の解析に失敗: %v", err)
	}
	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != testRedirectURI {
		t.Fatalf("リダイレクト先 = %q, want %q", got, testRedirectURI)
	}
	return loc.Query()
}

func (e *flowEnv) obtainCode(t *testing.T) string {
	t.Helper()
	csrf := e.issueCSRF(t)
	code := redirectQuery(t, e.postConsent(consentForm(csrf, nil), csrf)).Get("code")
	if code == "" {
		t.Fatal("認可コードが発行されていない")
	}
	return code
}

type tokenResult struct {
	status       int
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
}

func (e *flowEnv) postToken(t *testing.T, form url.Values) tokenResult {
	t.Helper()
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, newFormRequest("/oauth/token", form))
	result := tokenResult{status: rec.Code}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("token 応答の JSON 解析に失敗: %v", err)
	}
	return result
}

func assertTokenError(t *testing.T, got tokenResult, wantError string) {
	t.Helper()
	if got.status != http.StatusBadRequest || got.Error != wantError || got.AccessToken != "" {
		t.Errorf("token 応答 = %+v, want 400 %s", got, wantError)
	}
}

func codeForm(code string, over map[string]string) url.Values {
	return modified(url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {testClientID},
		"redirect_uri":  {testRedirectURI},
		"code_verifier": {testVerifier},
	}, over)
}

func refreshForm(refreshToken string, over map[string]string) url.Values {
	return modified(url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {testClientID},
	}, over)
}

func (e *flowEnv) obtainTokens(t *testing.T) tokenResult {
	t.Helper()
	tokens := e.postToken(t, codeForm(e.obtainCode(t), nil))
	if tokens.status != http.StatusOK {
		t.Fatalf("token 交換 = %+v, want 200", tokens)
	}
	return tokens
}

func (e *flowEnv) callWithBearer(accessToken string, next http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	rec := httptest.NewRecorder()
	e.srv.RequireBearer(next).ServeHTTP(rec, req)
	return rec
}

func (e *flowEnv) assertBearerAccepted(t *testing.T, accessToken string) {
	t.Helper()
	called := false
	rec := e.callWithBearer(accessToken, func(_ http.ResponseWriter, r *http.Request) {
		called = true
		if user := auth.UserFromContext(r.Context()); user == nil || user.ID != e.userID {
			t.Errorf("認証されたユーザー = %+v, want %s", user, e.userID)
		}
		if !HasScope(r.Context(), ScopeRead) || HasScope(r.Context(), ScopeWrite) {
			t.Error("許可した scope（read のみ）が引き継がれていない")
		}
	})
	if !called || rec.Code != http.StatusOK {
		t.Errorf("有効なアクセストークンが拒否された: %d", rec.Code)
	}
}

func (e *flowEnv) assertBearerRejected(t *testing.T, accessToken, wantChallenge string) {
	t.Helper()
	rec := e.callWithBearer(accessToken, func(http.ResponseWriter, *http.Request) {
		t.Error("認証できていないのに後続のハンドラが呼ばれた")
	})
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != wantChallenge {
		t.Errorf("WWW-Authenticate = %q, want %q", got, wantChallenge)
	}
}

const (
	missingTokenChallenge = `Bearer resource_metadata="` + testBaseURL + `/.well-known/oauth-protected-resource"`
	invalidTokenChallenge = missingTokenChallenge + `, error="invalid_token"`
)

func TestIntegrationAuthorizeRequiresLogin(t *testing.T) {
	e := newFlowEnv(t)
	target := "/oauth/authorize?" + authorizeQuery(nil).Encode()

	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusFound || loc.Path != "/auth/discord/login" || loc.Query().Get("next") != target {
		t.Errorf("status = %d, Location = %q, want ログイン後に元の認可リクエストへ戻る", rec.Code, loc)
	}

	csrf := e.issueCSRF(t)
	req := newFormRequest("/oauth/authorize", consentForm(csrf, nil))
	req.AddCookie(&http.Cookie{Name: consentCSRFCookieName, Value: csrf})
	rec = httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || e.countRows(t, "oauth_authorization_codes") != 0 {
		t.Errorf("未ログインの同意 = %d, want 401 で認可コードなし", rec.Code)
	}
}

func TestIntegrationConsentPage(t *testing.T) {
	e := newFlowEnv(t)
	const writeItem = "公演・チケットの新規登録などの書き込み"
	const loopbackWarning = "リダイレクト先がローカルアドレス"

	for _, tt := range []struct {
		name                    string
		over                    map[string]string
		wantWrite, wantLoopback bool
	}{
		{"read のみ・ローカルアドレス", nil, false, true},
		{"read write・Web のリダイレクト先", map[string]string{"scope": "read write", "redirect_uri": testWebRedirect}, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.getAuthorize(authorizeQuery(tt.over))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body: %s", rec.Code, rec.Body)
			}
			body := rec.Body.String()
			for _, want := range []string{testClientName, testClientID, testUserName} {
				if !strings.Contains(body, want) {
					t.Errorf("同意画面に %q が無い", want)
				}
			}
			if got := strings.Contains(body, writeItem); got != tt.wantWrite {
				t.Errorf("書き込み権限の表示 = %v, want %v", got, tt.wantWrite)
			}
			if got := strings.Contains(body, loopbackWarning); got != tt.wantLoopback {
				t.Errorf("ローカルアドレスの警告 = %v, want %v", got, tt.wantLoopback)
			}
		})
	}
}

func TestIntegrationAuthorizeDoesNotRedirectToUntrustedClient(t *testing.T) {
	e := newFlowEnv(t)
	csrf := e.issueCSRF(t)

	for name, over := range map[string]map[string]string{
		"client_id なし":       {"client_id": ""},
		"許可していない client_id":  {"client_id": "https://evil.example.com/client.json"},
		"redirect_uri なし":    {"redirect_uri": ""},
		"未登録の redirect_uri":  {"redirect_uri": "https://evil.example.com/callback"},
		"拒否でも未登録の URI へ戻さない": {"redirect_uri": "https://evil.example.com/callback", "action": "deny"},
	} {
		for method, rec := range map[string]*httptest.ResponseRecorder{
			http.MethodGet:  e.getAuthorize(authorizeQuery(over)),
			http.MethodPost: e.postConsent(consentForm(csrf, over), csrf),
		} {
			t.Run(method+" "+name, func(t *testing.T) {
				if rec.Code != http.StatusBadRequest {
					t.Errorf("status = %d, want 400", rec.Code)
				}
				if loc := rec.Header().Get("Location"); loc != "" {
					t.Errorf("信用できない宛先へリダイレクトしている: %q", loc)
				}
			})
		}
	}
	if n := e.countRows(t, "oauth_authorization_codes"); n != 0 {
		t.Errorf("認可コードが %d 件発行されている", n)
	}
}

func TestIntegrationAuthorizeErrorsAreReturnedToClient(t *testing.T) {
	e := newFlowEnv(t)
	csrf := e.issueCSRF(t)

	for _, tt := range []struct {
		name      string
		rec       *httptest.ResponseRecorder
		wantError string
		wantState []string
	}{
		{"不正なパラメータ", e.getAuthorize(authorizeQuery(map[string]string{"response_type": "token"})), "unsupported_response_type", []string{"state-1"}},
		{"state の無いリクエスト", e.getAuthorize(authorizeQuery(map[string]string{"response_type": "token", "state": ""})), "unsupported_response_type", nil},
		{"改ざんされた同意フォーム", e.postConsent(consentForm(csrf, map[string]string{"scope": "admin"}), csrf), "invalid_scope", []string{"state-1"}},
		{"ユーザーの拒否", e.postConsent(consentForm(csrf, map[string]string{"action": "deny"}), csrf), "access_denied", []string{"state-1"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := redirectQuery(t, tt.rec)
			if q.Get("error") != tt.wantError || q.Get("iss") != testBaseURL || q.Has("code") {
				t.Errorf("リダイレクトのクエリ = %v, want error=%s と iss", q, tt.wantError)
			}
			if got := q["state"]; strings.Join(got, ",") != strings.Join(tt.wantState, ",") {
				t.Errorf("state = %v, want %v", got, tt.wantState)
			}
		})
	}
	if n := e.countRows(t, "oauth_authorization_codes"); n != 0 {
		t.Errorf("認可コードが %d 件発行されている", n)
	}
}

func TestIntegrationConsentRequiresMatchingCSRFToken(t *testing.T) {
	e := newFlowEnv(t)
	csrf := e.issueCSRF(t)

	for _, tt := range []struct{ name, formToken, cookie string }{
		{"cookie なし", csrf, ""},
		{"フォームの token なし", "", csrf},
		{"どちらも空", "", ""},
		{"不一致", "attacker-token", csrf},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := e.postConsent(consentForm(csrf, map[string]string{"csrf_token": tt.formToken}), tt.cookie)
			if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
				t.Errorf("status = %d, Location = %q, want 400", rec.Code, rec.Header().Get("Location"))
			}
			if n := e.countRows(t, "oauth_authorization_codes"); n != 0 {
				t.Errorf("認可コードが %d 件発行されている", n)
			}
		})
	}
}

func TestIntegrationAuthorizationCodeFlow(t *testing.T) {
	e := newFlowEnv(t)
	csrf := e.issueCSRF(t)

	q := redirectQuery(t, e.postConsent(consentForm(csrf, nil), csrf))
	if q.Get("state") != "state-1" || q.Get("iss") != testBaseURL {
		t.Errorf("リダイレクトのクエリ = %v", q)
	}
	code := q.Get("code")

	tokens := e.postToken(t, codeForm(code, nil))
	if tokens.status != http.StatusOK || tokens.TokenType != "Bearer" || tokens.Scope != ScopeRead || tokens.ExpiresIn != 3600 || tokens.RefreshToken == "" {
		t.Fatalf("token 応答 = %+v", tokens)
	}
	e.assertBearerAccepted(t, tokens.AccessToken)

	assertTokenError(t, e.postToken(t, codeForm(code, nil)), "invalid_grant")
}

func TestIntegrationAuthorizationCodeRejected(t *testing.T) {
	e := newFlowEnv(t)

	for name, over := range map[string]map[string]string{
		"code_verifier が違う": {"code_verifier": strings.Repeat("x", 43)},
		"client_id が違う":     {"client_id": "muse"},
		"redirect_uri が違う":  {"redirect_uri": testWebRedirect},
	} {
		t.Run(name, func(t *testing.T) {
			code := e.obtainCode(t)
			assertTokenError(t, e.postToken(t, codeForm(code, over)), "invalid_grant")
			assertTokenError(t, e.postToken(t, codeForm(code, nil)), "invalid_grant")
		})
	}

	t.Run("期限切れ", func(t *testing.T) {
		code := e.obtainCode(t)
		e.srv.now = func() time.Time { return time.Now().Add(authorizationCodeTTL + time.Second) }
		defer func() { e.srv.now = time.Now }()
		assertTokenError(t, e.postToken(t, codeForm(code, nil)), "invalid_grant")
	})

	t.Run("存在しないコード", func(t *testing.T) {
		assertTokenError(t, e.postToken(t, codeForm("unknown", nil)), "invalid_grant")
	})

	if n := e.countRows(t, "oauth_tokens"); n != 0 {
		t.Errorf("トークンが %d 件発行されている", n)
	}
}

func TestTokenRequestValidation(t *testing.T) {
	srv := NewServer(nil, http.DefaultClient, testBaseURL, false)
	e := &flowEnv{srv: srv, mux: http.NewServeMux()}
	e.mux.HandleFunc("POST /oauth/token", srv.HandleToken)

	for _, tt := range []struct {
		name string
		form url.Values
		want string
	}{
		{"未対応の grant_type", url.Values{"grant_type": {"password"}}, "unsupported_grant_type"},
		{"code なし", codeForm("", map[string]string{"code": ""}), "invalid_request"},
		{"認可コード交換の client_id なし", codeForm("c", map[string]string{"client_id": ""}), "invalid_request"},
		{"code_verifier なし", codeForm("c", map[string]string{"code_verifier": ""}), "invalid_request"},
		{"refresh_token なし", refreshForm("", map[string]string{"refresh_token": ""}), "invalid_request"},
		{"refresh の client_id なし", refreshForm("r", map[string]string{"client_id": ""}), "invalid_request"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertTokenError(t, e.postToken(t, tt.form), tt.want)
		})
	}
}

func TestIntegrationRefreshRotatesTokens(t *testing.T) {
	e := newFlowEnv(t)
	old := e.obtainTokens(t)

	assertTokenError(t, e.postToken(t, refreshForm(old.RefreshToken, map[string]string{"client_id": "muse"})), "invalid_grant")
	e.assertBearerAccepted(t, old.AccessToken)

	rotated := e.postToken(t, refreshForm(old.RefreshToken, nil))
	if rotated.status != http.StatusOK || rotated.RefreshToken == "" || rotated.RefreshToken == old.RefreshToken {
		t.Fatalf("refresh 応答 = %+v", rotated)
	}
	e.assertBearerAccepted(t, rotated.AccessToken)
	e.assertBearerRejected(t, old.AccessToken, invalidTokenChallenge)
	assertTokenError(t, e.postToken(t, refreshForm(old.RefreshToken, nil)), "invalid_grant")
}

func TestIntegrationTokenExpiry(t *testing.T) {
	e := newFlowEnv(t)
	tokens := e.obtainTokens(t)
	issuedAt := time.Now()
	at := func(elapsed time.Duration) {
		e.srv.now = func() time.Time { return issuedAt.Add(elapsed) }
	}

	at(accessTokenTTL - time.Minute)
	e.assertBearerAccepted(t, tokens.AccessToken)
	at(accessTokenTTL + time.Minute)
	e.assertBearerRejected(t, tokens.AccessToken, invalidTokenChallenge)

	at(refreshTokenTTL + time.Minute)
	assertTokenError(t, e.postToken(t, refreshForm(tokens.RefreshToken, nil)), "invalid_grant")
	if n := e.countRows(t, "oauth_tokens"); n != 0 {
		t.Errorf("期限切れの refresh_token の行が残っている: %d 件", n)
	}
}

func TestIntegrationBearerChallenge(t *testing.T) {
	e := newFlowEnv(t)
	e.assertBearerRejected(t, "", missingTokenChallenge)
	e.assertBearerRejected(t, "unknown-token", invalidTokenChallenge)
}

func TestIntegrationRefreshOvertakenByAnotherRefresh(t *testing.T) {
	e := newFlowEnv(t)
	form := refreshForm(e.obtainTokens(t).RefreshToken, nil)

	var overtaken atomic.Bool
	var winner tokenResult
	e.srv.now = func() time.Time {
		if overtaken.CompareAndSwap(false, true) {
			winner = e.postToken(t, form)
		}
		return time.Now()
	}

	assertTokenError(t, e.postToken(t, form), "invalid_grant")
	if winner.status != http.StatusOK {
		t.Fatalf("先に完了した refresh = %+v, want 200", winner)
	}
	e.assertBearerAccepted(t, winner.AccessToken)
}
