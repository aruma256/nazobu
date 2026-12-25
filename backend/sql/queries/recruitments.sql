-- name: CreateRecruitment :exec
INSERT INTO recruitments (id, message, created_by_subject, created_at)
VALUES (?, ?, ?, NOW(6));

-- name: GetRecruitmentForUpdate :one
SELECT id, message, created_by_subject
FROM recruitments
WHERE id = ?
FOR UPDATE;

-- name: GetRecruitmentCreatedBySubject :one
SELECT created_by_subject
FROM recruitments
WHERE id = ?;

-- name: ListRecruitmentParticipantSubjects :many
SELECT subject
FROM recruitment_participants
WHERE recruitment_id = ?
ORDER BY created_at ASC, subject ASC;

-- name: CreateRecruitmentParticipant :exec
INSERT INTO recruitment_participants (recruitment_id, subject, created_at)
VALUES (?, ?, NOW(6));

-- name: DeleteRecruitmentParticipant :exec
DELETE FROM recruitment_participants
WHERE recruitment_id = ? AND subject = ?;

-- name: DeleteRecruitmentParticipants :exec
DELETE FROM recruitment_participants
WHERE recruitment_id = ?;

-- name: DeleteRecruitment :exec
DELETE FROM recruitments
WHERE id = ?;
