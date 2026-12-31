-- name: SaveBundledStorage :one
INSERT INTO storages (kind, endpoint, published_endpoint, region)
VALUES ('bundled', $1, $2, $3)
ON CONFLICT (kind) WHERE kind = 'bundled' DO UPDATE
SET endpoint = excluded.endpoint, published_endpoint = excluded.published_endpoint, region = excluded.region
RETURNING id;

-- name: ListBuckets :many
SELECT bucket FROM catalogs WHERE project_id = $1 AND storage_id = $2 ORDER BY bucket;

-- name: GetBundledKey :one
SELECT bundled_access_key, bundled_secret_key_sealed FROM projects WHERE id = $1;

-- name: SetBundledKey :exec
UPDATE projects SET bundled_access_key = $2, bundled_secret_key_sealed = $3 WHERE id = $1;
