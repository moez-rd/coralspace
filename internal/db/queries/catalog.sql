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

-- name: GetCatalogName :one
SELECT name FROM catalogs WHERE id = $1 AND project_id = $2;

-- name: CreateNamespace :execrows
-- Creates none if the catalog was deleted meanwhile.
INSERT INTO namespaces (catalog_id, name, properties)
SELECT c.id, @name::text, @properties::json
FROM catalogs c
WHERE c.id = @catalog_id
FOR KEY SHARE;

-- name: ListNamespaces :many
SELECT name FROM namespaces WHERE catalog_id = $1 ORDER BY name;

-- name: GetNamespaceProperties :one
SELECT properties FROM namespaces WHERE catalog_id = $1 AND name = $2;

-- name: LockNamespaceProperties :one
-- Changes of one namespace's properties wait for each other until the transaction ends.
SELECT properties FROM namespaces WHERE catalog_id = $1 AND name = $2 FOR NO KEY UPDATE;

-- name: SetNamespaceProperties :exec
UPDATE namespaces SET properties = $3 WHERE catalog_id = $1 AND name = $2;

-- name: DeleteNamespace :execrows
DELETE FROM namespaces WHERE catalog_id = $1 AND name = $2;
