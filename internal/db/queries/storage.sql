-- name: SaveBuiltInStorage :one
INSERT INTO storages (kind, endpoint, published_endpoint, region, path_style)
VALUES ('built_in', $1, $2, $3, true)
ON CONFLICT (kind) WHERE kind = 'built_in' DO UPDATE
SET endpoint = excluded.endpoint, published_endpoint = excluded.published_endpoint, region = excluded.region
RETURNING id;

-- name: ListStorages :many
SELECT sqlc.embed(s), ARRAY(
    SELECT c.name FROM catalogs c WHERE c.storage_id = s.id AND c.project_id = @project_id ORDER BY c.name
)::text[] AS catalogs
FROM storages s
WHERE s.kind = 'built_in' OR s.project_id = @project_id
ORDER BY s.kind, s.name;

-- name: GetStorageList :one
SELECT version,
    ARRAY(SELECT DISTINCT endpoint FROM storages WHERE kind = 's3' ORDER BY endpoint)::text[] AS endpoints,
    ARRAY(SELECT DISTINCT endpoint FROM storages WHERE kind = 's3' AND NOT path_style ORDER BY endpoint)::text[] AS with_bucket_hosts
FROM storage_list;

-- name: GetStorage :one
SELECT * FROM storages WHERE id = $1;

-- name: GetRegisteredStorage :one
SELECT * FROM storages WHERE project_id = @project_id::uuid AND name = @name::text;

-- name: RegisterStorage :one
INSERT INTO storages (kind, project_id, name, endpoint, region, path_style, access_key_id, secret_key_sealed, role_arn)
VALUES ('s3', @project_id::uuid, @name::text, @endpoint, @region, @path_style, @access_key_id::text, @secret_key_sealed, @role_arn)
RETURNING *;

-- name: ReplaceStorageKey :execrows
UPDATE storages SET access_key_id = @access_key_id::text, secret_key_sealed = @secret_key_sealed, key_replaced_at = now()
WHERE id = @id;

-- name: DeleteStorage :execrows
DELETE FROM storages WHERE project_id = @project_id::uuid AND name = @name::text;

-- name: ListBuckets :many
SELECT bucket FROM catalogs WHERE project_id = $1 AND storage_id = $2 ORDER BY bucket;

-- name: GetBuiltInKey :one
SELECT built_in_access_key, built_in_secret_key_sealed FROM projects WHERE id = $1;

-- name: SetBuiltInKey :exec
UPDATE projects SET built_in_access_key = $2, built_in_secret_key_sealed = $3 WHERE id = $1;
