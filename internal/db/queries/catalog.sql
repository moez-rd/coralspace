-- name: CreateCatalog :one
INSERT INTO catalogs (id, project_id, name, storage_id, bucket)
VALUES ($1, $2, $3, $4, $5)
RETURNING created_at;

-- name: ListCatalogs :many
SELECT name, bucket, created_at FROM catalogs WHERE project_id = $1 ORDER BY name;

-- name: GetCatalog :one
SELECT id, name, storage_id, bucket, created_at FROM catalogs WHERE project_id = $1 AND name = $2;

-- name: DeleteCatalog :one
DELETE FROM catalogs WHERE project_id = $1 AND name = $2 RETURNING storage_id, bucket;

-- name: GetCatalogID :one
SELECT c.id
FROM catalogs c
JOIN projects p ON p.id = c.project_id
WHERE p.id = @project_id AND p.name = @project_name AND c.name = @name;

-- name: GetCatalogByID :one
SELECT name, storage_id, bucket FROM catalogs WHERE id = $1 AND project_id = $2;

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

-- name: LockNamespace :one
-- What needs a free name or location in the namespace waits for the others until the transaction ends.
SELECT id FROM namespaces WHERE catalog_id = $1 AND name = $2 FOR NO KEY UPDATE;

-- name: FindTableConflict :one
-- With a slash at their ends, so that .../orders and .../orders_2 do not overlap.
SELECT
    coalesce(bool_or(name = @name::text), false)::boolean AS name_taken,
    coalesce(bool_or(
        starts_with(location || '/', @location::text || '/') OR starts_with(@location::text || '/', location || '/')
    ), false)::boolean AS location_taken
FROM tables
WHERE namespace_id = @namespace_id;

-- name: CreateTable :exec
INSERT INTO tables (namespace_id, name, location, metadata_location, metadata) VALUES ($1, $2, $3, $4, $5);

-- name: ListTables :many
SELECT t.name
FROM tables t
JOIN namespaces n ON n.id = t.namespace_id
WHERE n.catalog_id = @catalog_id AND n.name = @namespace
ORDER BY t.name;

-- name: ListTablesWithSnapshot :many
-- The current snapshot alone, as a table's metadata can hold thousands.
SELECT t.name, (
    SELECT snapshot
    FROM json_array_elements(t.metadata -> 'snapshots') AS snapshot
    WHERE snapshot ->> 'snapshot-id' = t.metadata ->> 'current-snapshot-id'
)::json AS snapshot
FROM tables t
JOIN namespaces n ON n.id = t.namespace_id
WHERE n.catalog_id = @catalog_id AND n.name = @namespace
ORDER BY t.name;

-- name: TableExists :one
SELECT EXISTS (
    SELECT 1
    FROM tables t
    JOIN namespaces n ON n.id = t.namespace_id
    WHERE n.catalog_id = @catalog_id AND n.name = @namespace AND t.name = @name
);

-- name: GetTable :one
SELECT t.location, t.metadata_location, t.metadata, t.created_at
FROM tables t
JOIN namespaces n ON n.id = t.namespace_id
WHERE n.catalog_id = @catalog_id AND n.name = @namespace AND t.name = @name;

-- name: LockTable :one
-- Commits to one table wait for each other until the transaction ends, as its drop and rename do.
SELECT t.id, t.location, t.metadata_location, t.metadata
FROM tables t
JOIN namespaces n ON n.id = t.namespace_id
WHERE n.catalog_id = @catalog_id AND n.name = @namespace AND t.name = @name
FOR UPDATE OF t;

-- name: SetTableMetadata :exec
UPDATE tables SET metadata_location = $2, metadata = $3 WHERE id = $1;

-- name: RenameTable :execrows
UPDATE tables SET name = @new_name WHERE namespace_id = @namespace_id AND name = @name;

-- name: DeleteTable :one
DELETE FROM tables t
USING namespaces n
WHERE n.id = t.namespace_id AND n.catalog_id = @catalog_id AND n.name = @namespace AND t.name = @name
RETURNING t.location;
