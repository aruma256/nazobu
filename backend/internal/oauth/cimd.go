package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	cimdFetchTimeout = 5 * time.Second
	cimdMaxBodySize  = 64 * 1024
	cimdCacheTTL     = 5 * time.Minute
)

type ClientMetadata struct {
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	ClientURI    string   `json:"client_uri"`
	RedirectURIs []string `json:"redirect_uris"`
}

// staticClients は CIMD に対応していないクライアントの事前登録。
var staticClients = map[string]*ClientMetadata{
	// Meta の Muse。ユーザーが Muse 側で client_id に "muse" を指定して接続する。
	"muse": {
		ClientID:     "muse",
		ClientName:   "Muse (Meta)",
		ClientURI:    "https://muse.ai/",
		RedirectURIs: []string{"https://agent.meta.ai/api/hatch/oauth/callback"},
	},
}

var allowedCIMDClientIDPrefixes = []string{
	"https://claude.ai/oauth/",
	"https://chatgpt.com/oauth/",
}

func isAllowedCIMDClientID(clientID string) bool {
	return slices.ContainsFunc(allowedCIMDClientIDPrefixes, func(prefix string) bool {
		return strings.HasPrefix(clientID, prefix)
	})
}

func fetchClientMetadata(ctx context.Context, client *http.Client, clientID string) (*ClientMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, cimdFetchTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clientID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	// CIMD の仕様はリダイレクトの追従を禁じている。追従すると client_id の許可リストも迂回される。
	noRedirectClient := *client
	noRedirectClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("CIMD の取得に失敗: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CIMD の取得に失敗: status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, cimdMaxBodySize))
	if err != nil {
		return nil, fmt.Errorf("CIMD の読み込みに失敗: %w", err)
	}

	var meta ClientMetadata
	if err := json.Unmarshal(body, &meta); err != nil {
		return nil, fmt.Errorf("CIMD が JSON として不正: %w", err)
	}
	if meta.ClientID != clientID {
		return nil, errors.New("CIMD の client_id が URL と一致しない")
	}
	if len(meta.RedirectURIs) == 0 {
		return nil, errors.New("CIMD に redirect_uris が無い")
	}
	return &meta, nil
}

func (s *Server) resolveClientMetadata(ctx context.Context, clientID string) (*ClientMetadata, error) {
	if meta, ok := staticClients[clientID]; ok {
		return meta, nil
	}
	if !isAllowedCIMDClientID(clientID) {
		return nil, errors.New("対応していないクライアント")
	}
	if meta := s.cimdCache.get(clientID, s.now()); meta != nil {
		return meta, nil
	}
	meta, err := fetchClientMetadata(ctx, s.httpClient, clientID)
	if err != nil {
		return nil, err
	}
	s.cimdCache.put(clientID, meta, s.now())
	return meta, nil
}

// 原則は完全一致。例外として、ループバック（http://localhost / http://127.0.0.1）は
// RFC 8252 7.3 に従い port を無視して比較する（Claude Code はセッションごとに ephemeral port を使う）。
func redirectURIAllowed(meta *ClientMetadata, requested string) bool {
	for _, registered := range meta.RedirectURIs {
		if redirectURIMatches(registered, requested) {
			return true
		}
	}
	return false
}

func redirectURIMatches(registered, requested string) bool {
	if registered == requested {
		return true
	}
	ru, err := url.Parse(registered)
	if err != nil {
		return false
	}
	qu, err := url.Parse(requested)
	if err != nil {
		return false
	}
	if ru.Scheme != "http" || qu.Scheme != "http" {
		return false
	}
	if !isLoopbackHost(ru.Hostname()) || ru.Hostname() != qu.Hostname() {
		return false
	}
	return ru.Path == qu.Path && ru.RawQuery == qu.RawQuery
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1"
}

func isLoopbackRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "http" && isLoopbackHost(u.Hostname())
}

type cimdCacheEntry struct {
	meta      *ClientMetadata
	fetchedAt time.Time
}

type cimdCache struct {
	mu      sync.Mutex
	entries map[string]cimdCacheEntry
}

func newCIMDCache() *cimdCache {
	return &cimdCache{entries: map[string]cimdCacheEntry{}}
}

func (c *cimdCache) get(clientID string, now time.Time) *ClientMetadata {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[clientID]
	if !ok || now.Sub(e.fetchedAt) > cimdCacheTTL {
		return nil
	}
	return e.meta
}

func (c *cimdCache) put(clientID string, meta *ClientMetadata, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[clientID] = cimdCacheEntry{meta: meta, fetchedAt: now}
}
