-- name: CreateOAuthAuthorizationCode :exec
INSERT INTO oauth_authorization_codes
  (id, code_hash, user_id, client_id, redirect_uri, scope, code_challenge, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, sqlc.arg('now'));

-- name: GetOAuthAuthorizationCodeByHash :one
SELECT id, user_id, client_id, redirect_uri, scope, code_challenge, expires_at
FROM oauth_authorization_codes
WHERE code_hash = ?;

-- name: DeleteOAuthAuthorizationCode :execrows
DELETE FROM oauth_authorization_codes WHERE id = ?;

-- name: CreateOAuthToken :exec
INSERT INTO oauth_tokens
  (id, user_id, client_id, scope,
   access_token_hash, access_token_expires_at,
   refresh_token_hash, refresh_token_expires_at,
   created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, sqlc.arg('now'), sqlc.arg('now'));

-- name: GetOAuthTokenUserByAccessTokenHash :one
SELECT u.id, u.display_name, u.avatar_url, u.role,
       t.id AS token_id, t.scope, t.access_token_expires_at
FROM oauth_tokens t
INNER JOIN users u ON u.id = t.user_id
WHERE t.access_token_hash = ?;

-- name: GetOAuthTokenByRefreshTokenHash :one
SELECT id, user_id, client_id, scope, refresh_token_expires_at
FROM oauth_tokens
WHERE refresh_token_hash = ?;

-- name: RotateOAuthToken :execrows
UPDATE oauth_tokens
SET access_token_hash = sqlc.arg('access_token_hash'),
    access_token_expires_at = sqlc.arg('access_token_expires_at'),
    refresh_token_hash = sqlc.arg('refresh_token_hash'),
    refresh_token_expires_at = sqlc.arg('refresh_token_expires_at'),
    updated_at = sqlc.arg('now')
WHERE id = sqlc.arg('id')
  AND refresh_token_hash = sqlc.arg('presented_refresh_token_hash');

-- name: DeleteOAuthTokenByID :exec
DELETE FROM oauth_tokens WHERE id = ?;
