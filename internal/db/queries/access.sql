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
