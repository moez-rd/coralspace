-- name: NextRunNumber :one
UPDATE projects SET last_run = last_run + 1 WHERE id = $1 RETURNING last_run;

-- name: CreateRun :exec
INSERT INTO runs (
    project_id, number, target_id, started_by, tool, tool_version, image, connection_id, connection_name, git_ref, git_path,
    catalog_name, namespace_name, parameters, run_as_id, run_as_name, memory_mib, time_limit_seconds, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: ListRuns :many
SELECT r.number, t.kind, t.name AS target, r.state, r.reason, r.cancel_requested, u.name AS started_by, r.created_at,
    r.started_at, r.ended_at
FROM runs r
JOIN targets t ON t.id = r.target_id
JOIN users u ON u.id = r.started_by
WHERE r.project_id = @project_id
    AND (sqlc.narg(target_id)::uuid IS NULL OR r.target_id = sqlc.narg(target_id)::uuid)
    AND (sqlc.narg(before)::bigint IS NULL OR r.number < sqlc.narg(before)::bigint)
ORDER BY r.number DESC
LIMIT @most;

-- name: GetRun :one
SELECT sqlc.embed(r), t.kind, t.name AS target, u.name AS started_by,
    coalesce(n.name, r.connection_name)::text AS connection, coalesce(a.name, r.run_as_name)::text AS run_as
FROM runs r
JOIN targets t ON t.id = r.target_id
JOIN users u ON u.id = r.started_by
LEFT JOIN connections n ON n.id = r.connection_id
LEFT JOIN service_accounts a ON a.id = r.run_as_id
WHERE r.project_id = $1 AND r.number = $2;

-- name: GetTargetOfRun :one
SELECT sqlc.embed(t), n.name AS connection, a.name AS run_as
FROM runs r
JOIN targets t ON t.id = r.target_id
JOIN connections n ON n.id = t.connection_id
JOIN service_accounts a ON a.id = t.run_as_id
WHERE r.project_id = $1 AND r.number = $2;

-- name: ListActiveRunsUsing :many
SELECT number
FROM runs
WHERE project_id = @project_id AND state IN ('queued', 'running')
    AND @id::uuid IN (target_id, connection_id, run_as_id)
ORDER BY number;

-- name: CancelRun :execrows
-- A queued run ends here. A running one ends when its launcher has stopped it.
UPDATE runs
SET cancel_requested = true,
    state = CASE state WHEN 'queued' THEN 'cancelled' ELSE state END,
    ended_at = CASE state WHEN 'queued' THEN @now::timestamptz END
WHERE id = @id AND state IN ('queued', 'running');

-- name: ClaimRun :one
-- The next of a project is the oldest run whose target has none running. If that one does not fit, those behind it
-- wait too. Of the next ones of all projects, the oldest that fits is claimed. Claims must not run side by side: two
-- could each see room for one.
UPDATE runs
SET state = 'running', launcher = @launcher::text, claimed_at = @now::timestamptz,
    lease_expires_at = @lease_expires_at::timestamptz
WHERE state = 'queued' AND id = (
    SELECT next.id
    FROM (
        SELECT DISTINCT ON (q.project_id) q.id, q.project_id, q.memory_mib
        FROM runs q
        WHERE q.state = 'queued'
            AND NOT EXISTS (SELECT 1 FROM runs r WHERE r.target_id = q.target_id AND r.state = 'running')
        ORDER BY q.project_id, q.number
    ) next
    JOIN projects p ON p.id = next.project_id
    WHERE next.memory_mib <= @free_memory_mib::integer
        AND next.memory_mib + (
            SELECT coalesce(sum(r.memory_mib), 0) FROM runs r WHERE r.project_id = p.id AND r.state = 'running'
        ) <= p.memory_quota_mib
    ORDER BY next.id
    LIMIT 1
)
RETURNING id;

-- name: ListActiveRuns :many
SELECT number, target_id, state, memory_mib
FROM runs
WHERE project_id = $1 AND state IN ('queued', 'running')
ORDER BY number;

-- name: GetMemoryInUse :one
SELECT coalesce(sum(memory_mib), 0)::bigint FROM runs WHERE project_id = $1 AND state = 'running';

-- name: FailRunsOverQuota :exec
UPDATE runs
SET state = 'failed', reason = 'over_quota', ended_at = @now::timestamptz
WHERE project_id = @project_id AND state = 'queued' AND memory_mib > @memory_quota_mib::integer;

-- name: GetClaimedRun :one
SELECT sqlc.embed(r), p.name AS project, t.kind, t.name AS target
FROM runs r
JOIN projects p ON p.id = r.project_id
JOIN targets t ON t.id = r.target_id
WHERE r.id = $1;

-- name: ListCancelsFor :many
SELECT id
FROM runs
WHERE state = 'running' AND cancel_requested AND launcher = @launcher::text
    AND id <> ALL(coalesce(@known::bigint[], '{}'))
ORDER BY id;

-- name: CountRunsOf :one
SELECT count(*) FROM runs WHERE launcher = @launcher::text AND state = 'running';

-- name: RenewLease :execrows
UPDATE runs SET lease_expires_at = @lease_expires_at::timestamptz
WHERE id = @id AND launcher = @launcher::text AND state = 'running';

-- name: StartRun :execrows
UPDATE runs SET started_at = coalesce(started_at, @now::timestamptz), image_id = @image_id::text
WHERE id = @id AND launcher = @launcher::text AND state = 'running';

-- name: LockRunOf :one
-- Reports on one run wait for each other until the transaction ends.
SELECT * FROM runs WHERE id = @id AND launcher = @launcher::text AND state = 'running' FOR UPDATE;

-- name: AddRunEvent :exec
INSERT INTO run_events (run_id, sequence, at, event) VALUES ($1, $2, $3, $4);

-- name: AddRunLog :exec
INSERT INTO run_log (run_id, sequence, text) VALUES ($1, $2, $3);

-- name: SetRunOutput :exec
UPDATE runs
SET last_batch = $2, event_count = $3, event_bytes = $4, events_cut = $5, log_bytes = $6, log_cut = $7,
    result_ok = $8, result_error = $9, result = $10, result_cut = $11
WHERE id = $1;

-- name: EndRun :exec
UPDATE runs
SET state = $2, reason = $3, exit_code = $4, error = $5, ended_at = $6, lease_expires_at = NULL
WHERE id = $1;

-- name: FailLostRuns :many
UPDATE runs
SET state = 'failed', reason = 'lost', ended_at = @now::timestamptz, lease_expires_at = NULL
WHERE state = 'running' AND lease_expires_at < @now::timestamptz
RETURNING id, launcher;

-- name: ListRunEvents :many
SELECT sequence, at, event FROM run_events WHERE run_id = $1 AND sequence > $2 ORDER BY sequence LIMIT $3;

-- name: ListRunLog :many
SELECT sequence, text FROM run_log WHERE run_id = $1 AND sequence > $2 ORDER BY sequence LIMIT $3;

-- name: ListRunLogEnd :many
SELECT text FROM run_log WHERE run_id = $1 ORDER BY sequence DESC LIMIT $2;
