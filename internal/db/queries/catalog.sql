-- name: CreateCatalog :one
INSERT INTO catalogs (id, project_id, name, storage_id, bucket)
VALUES ($1, $2, $3, $4, $5)
RETURNING created_at;

-- name: ListCatalogs :many
SELECT name, created_at FROM catalogs WHERE project_id = $1 ORDER BY name;

-- name: GetCatalog :one
SELECT name, created_at FROM catalogs WHERE project_id = $1 AND name = $2;

-- name: DeleteCatalog :one
DELETE FROM catalogs WHERE project_id = $1 AND name = $2 RETURNING bucket;

-- name: GetCatalogID :one
SELECT c.id
FROM catalogs c
JOIN projects p ON p.id = c.project_id
WHERE p.id = @project_id AND p.name = @project_name AND c.name = @name;
