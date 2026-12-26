package oauth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aruma256/nazobu/backend/internal/auth"
)

var errInvalidAccessToken = errors.New("アクセストークンが無効か期限切れ")

func (s *Server) RequireBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r)
		if !ok {
			s.writeUnauthorized(w, "")
			return
		}
		user, scope, err := s.lookupAccessToken(r.Context(), raw)
		if errors.Is(err, errInvalidAccessToken) {
			s.writeUnauthorized(w, "invalid_token")
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "operation failed", "operation", "AuthenticateBearer", "stage", "lookup_token")
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
			return
		}
		ctx := auth.WithUser(r.Context(), user)
		ctx = withGrantedScope(ctx, scope)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type grantedScopeContextKey struct{}

func withGrantedScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, grantedScopeContextKey{}, scope)
}

func HasScope(ctx context.Context, scope string) bool {
	granted, _ := ctx.Value(grantedScopeContextKey{}).(string)
	return scopeContains(granted, scope)
}

func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	scheme, token, found := strings.Cut(h, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func (s *Server) lookupAccessToken(ctx context.Context, raw string) (*auth.User, string, error) {
	row, err := s.q.GetOAuthTokenUserByAccessTokenHash(ctx, hashToken(raw))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", errInvalidAccessToken
	}
	if err != nil {
		return nil, "", err
	}
	if s.now().After(row.AccessTokenExpiresAt) {
		return nil, "", errInvalidAccessToken
	}
	return &auth.User{
		ID:          row.ID,
		DisplayName: row.DisplayName,
		AvatarURL:   row.AvatarUrl,
		Role:        row.Role,
	}, row.Scope, nil
}

func (s *Server) writeUnauthorized(w http.ResponseWriter, errorCode string) {
	challenge := fmt.Sprintf("Bearer resource_metadata=%q", s.protectedResourceMetadataURL())
	if errorCode != "" {
		challenge += fmt.Sprintf(", error=%q", errorCode)
	}
	w.Header().Set("WWW-Authenticate", challenge)
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
}
