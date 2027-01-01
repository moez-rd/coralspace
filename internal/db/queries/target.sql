-- name: ListTargets :many
SELECT sqlc.embed(t), n.name AS connection, a.name AS run_as
FROM targets t
JOIN connections n ON n.id = t.connection_id
JOIN service_accounts a ON a.id = t.run_as_id
WHERE t.project_id = $1 AND t.kind = $2
ORDER BY t.name;

-- name: GetTarget :one
SELECT sqlc.embed(t), n.name AS connection, a.name AS run_as
FROM targets t
JOIN connections n ON n.id = t.connection_id
JOIN service_accounts a ON a.id = t.run_as_id
WHERE t.project_id = $1 AND t.kind = $2 AND t.name = $3;

-- name: CreateTarget :exec
INSERT INTO targets (
    project_id, kind, name, tool, connection_id, git_ref, git_path, catalog_name, namespace_name, parameters, run_as_id,
    memory_mib, time_limit_seconds
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: ChangeTarget :execrows
UPDATE targets
SET name = $2, tool = $3, connection_id = $4, git_ref = $5, git_path = $6, catalog_name = $7, namespace_name = $8,
    parameters = $9, run_as_id = $10, memory_mib = $11, time_limit_seconds = $12, changed_at = now()
WHERE id = $1;

-- name: DeleteTarget :execrows
DELETE FROM targets WHERE project_id = $1 AND kind = $2 AND name = $3;

-- name: ListTargetsUsing :many
SELECT kind, name
FROM targets
WHERE project_id = @project_id AND @id::uuid IN (connection_id, run_as_id)
ORDER BY kind, name;
