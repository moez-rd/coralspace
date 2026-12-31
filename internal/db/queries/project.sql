-- name: CreateProject :one
INSERT INTO projects (name, display_name, created_by)
VALUES ($1, $2, $3)
RETURNING id, created_at;

-- name: ListProjects :many
SELECT id, name, display_name, created_at FROM projects ORDER BY lower(display_name);

-- name: ListProjectsOfUser :many
SELECT p.id, p.name, p.display_name, m.role
FROM projects p
JOIN members m ON m.project_id = p.id
WHERE m.user_id = $1
ORDER BY lower(p.display_name);

-- name: GetProjectOfUser :one
SELECT p.id, p.name, p.display_name, m.role
FROM projects p
JOIN members m ON m.project_id = p.id
WHERE p.name = $1 AND m.user_id = $2;

-- name: HoldProject :one
-- Keeps the project from being deleted until the transaction ends.
SELECT id FROM projects WHERE name = $1 FOR KEY SHARE;

-- name: LockProject :exec
-- Changes of one project wait for each other until the transaction ends.
SELECT 1 FROM projects WHERE name = $1 FOR NO KEY UPDATE;

-- name: SetDisplayName :exec
UPDATE projects SET display_name = $2 WHERE id = $1;

-- name: DeleteProject :one
DELETE FROM projects WHERE name = $1 RETURNING built_in_access_key;
