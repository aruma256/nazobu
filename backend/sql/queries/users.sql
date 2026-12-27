-- name: ListUsers :many
SELECT id, display_name
FROM users
ORDER BY display_name COLLATE NOCASE ASC, id ASC;

-- name: CountUsersByIDs :one
SELECT COUNT(*) FROM users
WHERE id IN (sqlc.slice('ids'));

-- name: CreateUser :exec
INSERT INTO users (id, display_name, avatar_url, created_at, updated_at)
VALUES (?, ?, ?, sqlc.arg('now'), sqlc.arg('now'));

-- name: UpdateUserProfile :exec
UPDATE users
SET display_name = ?, avatar_url = ?, updated_at = sqlc.arg('now')
WHERE id = ?;

-- name: UpdateUserRole :exec
UPDATE users
SET role = ?, updated_at = sqlc.arg('now')
WHERE id = ?;
