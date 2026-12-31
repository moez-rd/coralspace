-- name: SaveBuiltInStorage :one
INSERT INTO storages (kind, endpoint, published_endpoint, region)
VALUES ('built_in', $1, $2, $3)
ON CONFLICT (kind) WHERE kind = 'built_in' DO UPDATE
SET endpoint = excluded.endpoint, published_endpoint = excluded.published_endpoint, region = excluded.region
RETURNING id;

-- name: ListBuckets :many
SELECT bucket FROM catalogs WHERE project_id = $1 AND storage_id = $2 ORDER BY bucket;

-- name: GetBuiltInKey :one
SELECT built_in_access_key, built_in_secret_key_sealed FROM projects WHERE id = $1;

-- name: SetBuiltInKey :exec
UPDATE projects SET built_in_access_key = $2, built_in_secret_key_sealed = $3 WHERE id = $1;
