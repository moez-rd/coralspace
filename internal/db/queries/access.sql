-- name: SignInUser :one
INSERT INTO users (issuer, subject, email, name)
VALUES ($1, $2, $3, $4)
ON CONFLICT (issuer, subject) DO UPDATE
SET email = excluded.email, name = excluded.name, last_sign_in = now()
RETURNING id;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, id_token, expires_at)
VALUES (@token_hash, @user_id, @id_token, now() + make_interval(secs => @lifetime_seconds::float8));

-- name: GetSessionUser :one
SELECT u.id, u.email, u.name
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now();

-- name: DeleteSession :one
DELETE FROM sessions WHERE token_hash = $1 RETURNING id_token;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= now();

-- name: GetUserByEmail :one
SELECT id, email, name FROM users WHERE lower(email) = lower(@email);

-- name: MakeOwner :execrows
INSERT INTO members (project_id, user_id, role)
VALUES ($1, $2, 'owner')
ON CONFLICT (project_id, user_id) DO UPDATE SET role = 'owner' WHERE members.role <> 'owner';

-- name: ListOwners :many
SELECT m.project_id, u.id, u.email, u.name
FROM members m
JOIN users u ON u.id = m.user_id
WHERE m.role = 'owner'
ORDER BY lower(u.name), u.email;

-- name: ListMembers :many
SELECT u.id, u.email, u.name, m.role, m.added_at
FROM members m
JOIN users u ON u.id = m.user_id
WHERE m.project_id = $1
ORDER BY lower(u.name), u.email;

-- name: AddMember :one
INSERT INTO members (project_id, user_id, role)
VALUES ($1, $2, $3)
ON CONFLICT (project_id, user_id) DO NOTHING
RETURNING added_at;

-- name: ChangeRole :one
UPDATE members m
SET role = $3
FROM users u
WHERE m.project_id = $1 AND m.user_id = $2 AND u.id = m.user_id
RETURNING u.id, u.email, u.name, m.role, m.added_at;

-- name: RemoveMember :execrows
DELETE FROM members WHERE project_id = $1 AND user_id = $2;

-- name: HasOwner :one
SELECT EXISTS (SELECT 1 FROM members WHERE project_id = $1 AND role = 'owner');

-- name: GetRole :one
SELECT role FROM members WHERE project_id = $1 AND user_id = $2;

-- name: GiveGrant :one
INSERT INTO grants (
    project_id, principal_kind, principal_id, object_kind, catalog_name, namespace_name, table_name, level, given_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (project_id, principal_kind, principal_id, catalog_name, namespace_name, table_name) DO UPDATE
SET level = excluded.level, given_by = excluded.given_by, given_at = now()
RETURNING id;

-- name: ListGrants :many
SELECT g.id, g.principal_kind, g.principal_id,
    coalesce(u.name, a.name)::text AS name, coalesce(u.email, '')::text AS email,
    g.catalog_name, g.namespace_name, g.table_name, g.level,
    (NOT EXISTS (
        SELECT 1
        FROM catalogs c
        LEFT JOIN namespaces n ON n.catalog_id = c.id AND n.name = g.namespace_name
        LEFT JOIN tables t ON t.namespace_id = n.id AND t.name = g.table_name
        WHERE c.project_id = g.project_id AND c.name = g.catalog_name
          AND (g.object_kind = 'catalog' OR n.id IS NOT NULL)
          AND (g.object_kind <> 'table' OR t.id IS NOT NULL)
    ))::boolean AS waiting,
    giver.name AS given_by, g.given_at
FROM grants g
LEFT JOIN users u ON g.principal_kind = 'user' AND u.id = g.principal_id
LEFT JOIN service_accounts a ON g.principal_kind = 'service_account' AND a.id = g.principal_id
JOIN users giver ON giver.id = g.given_by
WHERE g.project_id = $1
ORDER BY lower(coalesce(u.name, a.name)), u.email, g.catalog_name, g.namespace_name, g.table_name;

-- name: ListGrantsOfPrincipal :many
SELECT catalog_name, namespace_name, table_name, level
FROM grants
WHERE project_id = $1 AND principal_kind = $2 AND principal_id = $3;

-- name: TakeGrant :execrows
DELETE FROM grants WHERE project_id = $1 AND id = $2;

-- name: TakeGrantsOfPrincipal :exec
DELETE FROM grants WHERE project_id = $1 AND principal_kind = $2 AND principal_id = $3;

-- name: TakeGrantsInCatalog :exec
DELETE FROM grants WHERE project_id = $1 AND catalog_name = $2;

-- name: TakeGrantsOnTable :exec
DELETE FROM grants WHERE project_id = $1 AND catalog_name = $2 AND namespace_name = $3 AND table_name = $4;

-- name: ListServiceAccounts :many
SELECT id, name, enabled, created_at FROM service_accounts WHERE project_id = $1 ORDER BY name;

-- name: ListServiceAccountSecrets :many
SELECT s.id, s.account_id, s.ending, s.created_at, s.last_used_at
FROM service_account_secrets s
JOIN service_accounts a ON a.id = s.account_id
WHERE a.project_id = $1
ORDER BY s.created_at, s.id;

-- name: GetServiceAccountID :one
SELECT id FROM service_accounts WHERE project_id = $1 AND name = $2;

-- name: CreateServiceAccount :one
INSERT INTO service_accounts (project_id, name) VALUES ($1, $2) RETURNING id;

-- name: EnableServiceAccount :exec
UPDATE service_accounts SET enabled = $3 WHERE project_id = $1 AND id = $2;

-- name: DeleteServiceAccount :execrows
DELETE FROM service_accounts WHERE project_id = $1 AND id = $2;

-- name: CreateServiceAccountSecret :exec
INSERT INTO service_account_secrets (account_id, hash, ending) VALUES ($1, $2, $3);

-- name: DeleteServiceAccountSecret :execrows
DELETE FROM service_account_secrets s
USING service_accounts a
WHERE a.project_id = @project_id AND a.id = @account_id AND s.account_id = a.id AND s.id = @id;

-- name: UseServiceAccountSecret :one
UPDATE service_account_secrets s
SET last_used_at = now()
FROM service_accounts a
WHERE s.account_id = $1 AND s.hash = $2 AND a.id = s.account_id AND a.enabled
RETURNING a.project_id;

-- name: GetProjectOfServiceAccount :one
SELECT project_id FROM service_accounts WHERE id = $1 AND enabled;

-- name: LockSigningKeys :exec
-- Only one request at a time replaces the signing key.
SELECT pg_advisory_xact_lock(hashtext('signing_keys'));

-- name: ListSigningKeys :many
SELECT id, private_key_sealed, public_key, signs_from FROM signing_keys ORDER BY signs_from DESC;

-- name: AddSigningKey :exec
INSERT INTO signing_keys (private_key_sealed, public_key, signs_from) VALUES ($1, $2, $3);

-- name: DeleteSigningKeysBefore :exec
DELETE FROM signing_keys WHERE signs_from < $1;

-- name: GetBearerOfRun :one
-- Nothing once the run is not running, or its service account is disabled.
SELECT a.id AS account_id, r.time_limit_seconds
FROM runs r
JOIN service_accounts a ON a.id = r.run_as_id
WHERE r.project_id = $1 AND r.number = $2 AND r.state = 'running' AND a.enabled;
