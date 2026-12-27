-- name: GetUserIDByIdentity :one
SELECT user_id
FROM user_identities
WHERE provider = ? AND subject = ?;

-- name: CreateUserIdentity :exec
INSERT INTO user_identities (user_id, provider, subject, created_at, updated_at)
VALUES (?, ?, ?, sqlc.arg('now'), sqlc.arg('now'));

-- name: GetDiscordSubjectByUserID :one
SELECT subject FROM user_identities WHERE user_id = ? AND provider = 'discord';
