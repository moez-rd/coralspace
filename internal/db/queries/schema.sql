-- name: LockSchema :exec
-- Two `serve` starting at once must not both apply the schema.
SELECT pg_advisory_xact_lock(hashtext('coralspace_schema'));

-- name: ListRelations :many
SELECT c.relname::text
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
  AND n.nspname <> 'information_schema'
  AND n.nspname NOT LIKE 'pg\_%'
  -- Hosted PostgreSQL often puts the views of extensions into a new database.
  AND NOT EXISTS (
      SELECT 1
      FROM pg_catalog.pg_depend d
      WHERE d.classid = 'pg_catalog.pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e'
  )
ORDER BY c.relname;

-- name: GetSchemaHash :one
SELECT hash FROM coralspace_schema;

-- name: SetSchemaHash :exec
INSERT INTO coralspace_schema (hash) VALUES ($1);
