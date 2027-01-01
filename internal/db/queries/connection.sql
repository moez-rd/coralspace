-- name: ListConnections :many
SELECT * FROM connections WHERE project_id = $1 ORDER BY name;

-- name: GetConnection :one
SELECT * FROM connections WHERE project_id = $1 AND name = $2;

-- name: CreateConnection :one
INSERT INTO connections (project_id, name, kind, fields, secret_sealed)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ChangeConnection :one
UPDATE connections SET name = $2, fields = $3, secret_sealed = $4, changed_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteConnection :exec
DELETE FROM connections WHERE id = $1;

-- name: GetConnectionByID :one
SELECT * FROM connections WHERE id = $1;
