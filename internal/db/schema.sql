-- There are no migrations: `serve` uses this hash to refuse a database that another version of this file made.
CREATE TABLE coralspace_schema (
    hash text NOT NULL
);

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    issuer text NOT NULL,
    subject text NOT NULL,
    email text NOT NULL,
    name text NOT NULL,
    first_sign_in timestamptz NOT NULL DEFAULT now(),
    last_sign_in timestamptz NOT NULL DEFAULT now(),
    UNIQUE (issuer, subject)
);
CREATE UNIQUE INDEX users_email ON users (lower(email));

CREATE TABLE sessions (
    -- Only the hash, so that whoever reads the database cannot take over a session.
    token_hash bytea PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    -- The provider asks for it at sign-out, to end its own session without a question.
    id_token text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_expires_at ON sessions (expires_at);

CREATE TABLE projects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    display_name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid NOT NULL REFERENCES users,
    -- The project's user on the built-in storage. Both are empty until its first catalog there.
    built_in_access_key text,
    built_in_secret_key_sealed bytea,
    -- The number of its newest run. Kept here, so that no number comes again once its run is deleted.
    last_run bigint NOT NULL DEFAULT 0,
    -- What its running runs may take together.
    memory_quota_mib integer NOT NULL CHECK (memory_quota_mib >= 0),
    CHECK ((built_in_access_key IS NULL) = (built_in_secret_key_sealed IS NULL))
);
CREATE UNIQUE INDEX projects_name ON projects (name);

CREATE TABLE members (
    project_id uuid NOT NULL REFERENCES projects ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users,
    role text NOT NULL CHECK (role IN ('owner', 'member')),
    added_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX members_user_id ON members (user_id);

CREATE TABLE service_accounts (
    -- Also its client id.
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects ON DELETE CASCADE,
    name text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX service_accounts_name ON service_accounts (project_id, name);

CREATE TABLE service_account_secrets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id uuid NOT NULL REFERENCES service_accounts ON DELETE CASCADE,
    hash bytea NOT NULL,
    -- The secret's last characters, by which an owner tells two secrets apart.
    ending text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    UNIQUE (account_id, hash)
);

-- A key signs until the next one does, and stays published until the last token it signed has expired.
CREATE TABLE signing_keys (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    private_key_sealed bytea NOT NULL,
    public_key bytea NOT NULL,
    signs_from timestamptz NOT NULL
);

CREATE TABLE storages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind text NOT NULL CHECK (kind IN ('built_in', 's3')),
    -- The built-in one serves every project, and serve is configured with its key.
    project_id uuid REFERENCES projects ON DELETE CASCADE,
    name text,
    endpoint text NOT NULL,
    published_endpoint text,
    region text NOT NULL,
    path_style boolean NOT NULL,
    access_key_id text,
    secret_key_sealed bytea,
    role_arn text,
    created_at timestamptz NOT NULL DEFAULT now(),
    key_replaced_at timestamptz,
    CHECK (kind = 'built_in' OR (
        project_id IS NOT NULL AND name IS NOT NULL AND access_key_id IS NOT NULL AND secret_key_sealed IS NOT NULL
    ))
);
CREATE UNIQUE INDEX storages_built_in ON storages (kind) WHERE kind = 'built_in';
CREATE UNIQUE INDEX storages_name ON storages (project_id, name);

-- One row. Its version grows with every storage that is registered or deleted, so that whoever keeps the list of them can
-- tell an old one.
CREATE TABLE storage_list (
    version bigint NOT NULL
);
INSERT INTO storage_list VALUES (0);

CREATE FUNCTION change_storage_list() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE storage_list SET version = version + 1;
    RETURN NULL;
END;
$$;
-- A trigger, since a project that is deleted takes its storage with it.
CREATE TRIGGER storages_change_list AFTER INSERT OR DELETE ON storages
FOR EACH ROW EXECUTE FUNCTION change_storage_list();

CREATE TABLE catalogs (
    id uuid PRIMARY KEY,
    -- Without ON DELETE: a project that holds a catalog is not deleted.
    project_id uuid NOT NULL CONSTRAINT catalogs_project REFERENCES projects,
    name text NOT NULL,
    -- Without ON DELETE: a storage that a catalog uses is not deleted.
    storage_id uuid NOT NULL CONSTRAINT catalogs_storage REFERENCES storages,
    bucket text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX catalogs_name ON catalogs (project_id, name);
CREATE UNIQUE INDEX catalogs_bucket ON catalogs (storage_id, bucket);

CREATE TABLE namespaces (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Without ON DELETE: a catalog that holds a namespace is not deleted.
    catalog_id uuid NOT NULL CONSTRAINT namespaces_catalog REFERENCES catalogs,
    name text NOT NULL,
    -- Not jsonb, which refuses the character \u0000 that a client may send.
    properties json NOT NULL
);
CREATE UNIQUE INDEX namespaces_name ON namespaces (catalog_id, name);

CREATE TABLE tables (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Without ON DELETE: a namespace that holds a table is not dropped.
    namespace_id uuid NOT NULL CONSTRAINT tables_namespace REFERENCES namespaces,
    name text NOT NULL,
    -- Never inside another table's, nor around it: a key for one table reaches all files under its location.
    location text NOT NULL,
    metadata_location text NOT NULL,
    -- What the file at metadata_location holds. Not jsonb, for the reason of namespaces.properties.
    metadata json NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX tables_name ON tables (namespace_id, name);

-- On names, not ids: a grant outlives its object, and may be given before anything has the name.
CREATE TABLE grants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects ON DELETE CASCADE,
    principal_kind text NOT NULL CHECK (principal_kind IN ('user', 'service_account')),
    principal_id uuid NOT NULL,
    object_kind text NOT NULL CHECK (object_kind IN ('catalog', 'namespace', 'table')),
    catalog_name text NOT NULL,
    -- Empty on a catalog, as the table's name is on a catalog or namespace.
    namespace_name text NOT NULL CHECK ((namespace_name = '') = (object_kind = 'catalog')),
    table_name text NOT NULL CHECK ((table_name = '') = (object_kind <> 'table')),
    level text NOT NULL CHECK (level IN ('read', 'write')),
    given_by uuid NOT NULL REFERENCES users,
    given_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, principal_kind, principal_id, catalog_name, namespace_name, table_name)
);

CREATE TABLE connections (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects ON DELETE CASCADE,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('postgres', 'git')),
    fields jsonb NOT NULL,
    -- Empty for a public Git repository.
    secret_sealed bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX connections_name ON connections (project_id, name);

-- What runs run: ingestions and transformations.
CREATE TABLE targets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid NOT NULL REFERENCES projects ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('ingestion', 'transformation')),
    name text NOT NULL,
    -- As the configuration names it, which may drop it later.
    tool text NOT NULL,
    -- Without ON DELETE, as the account: what a target uses is not deleted.
    connection_id uuid NOT NULL REFERENCES connections,
    -- Of a transformation. The path is empty for the root of the repository.
    git_ref text,
    git_path text,
    -- Names, as in grants: the first run may make the namespace, and a catalog may be deleted under a target.
    catalog_name text NOT NULL,
    namespace_name text NOT NULL,
    parameters jsonb NOT NULL,
    run_as_id uuid NOT NULL REFERENCES service_accounts,
    -- Empty for those of the tool.
    memory_mib integer,
    time_limit_seconds integer,
    created_at timestamptz NOT NULL DEFAULT now(),
    changed_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'transformation') = (git_ref IS NOT NULL) AND (git_ref IS NULL) = (git_path IS NULL))
);
CREATE UNIQUE INDEX targets_name ON targets (project_id, name);

-- A run keeps the settings that its target had when it was made.
CREATE TABLE runs (
    -- Counts the runs of all projects, so only launchers get it: it would tell a member or a tool how busy others are.
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects ON DELETE CASCADE,
    -- Counts the runs of the project. Everyone but launchers knows the run by it.
    number bigint NOT NULL,
    target_id uuid NOT NULL REFERENCES targets ON DELETE CASCADE,
    started_by uuid NOT NULL REFERENCES users,
    tool text NOT NULL,
    tool_version text NOT NULL,
    image text NOT NULL,
    -- Empty once the connection is deleted, as the account. The names are for a run that outlives them.
    connection_id uuid REFERENCES connections ON DELETE SET NULL,
    connection_name text NOT NULL,
    git_ref text,
    git_path text,
    catalog_name text NOT NULL,
    namespace_name text NOT NULL,
    parameters jsonb NOT NULL,
    run_as_id uuid REFERENCES service_accounts ON DELETE SET NULL,
    run_as_name text NOT NULL,
    memory_mib integer NOT NULL,
    time_limit_seconds integer NOT NULL,

    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'succeeded', 'failed', 'cancelled')),
    reason text CHECK (reason IN ('tool_error', 'out_of_memory', 'time_limit', 'no_result', 'interrupted', 'lost', 'not_started', 'over_quota')),
    cancel_requested boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL,
    claimed_at timestamptz,
    -- When its container did.
    started_at timestamptz,
    ended_at timestamptz,
    -- The one that claimed the run. Nothing else may report on it.
    launcher text,
    lease_expires_at timestamptz,

    image_id text,
    exit_code integer,
    -- What the tool said last about why it failed.
    error text,
    -- Empty while the tool has given no result.
    result_ok boolean,
    result_error text,
    -- Not jsonb, for the reason of namespaces.properties, as the events.
    result json,
    result_cut boolean NOT NULL DEFAULT false,
    -- The number of the last batch of events and log. One that comes again is skipped.
    last_batch integer NOT NULL DEFAULT 0,
    event_count integer NOT NULL DEFAULT 0,
    event_bytes bigint NOT NULL DEFAULT 0,
    events_cut boolean NOT NULL DEFAULT false,
    log_bytes bigint NOT NULL DEFAULT 0,
    log_cut boolean NOT NULL DEFAULT false,
    CHECK ((state = 'running') = (lease_expires_at IS NOT NULL)),
    CHECK ((state IN ('queued', 'running')) = (ended_at IS NULL)),
    CHECK ((state = 'failed') = (reason IS NOT NULL))
);
CREATE UNIQUE INDEX runs_number ON runs (project_id, number);
CREATE INDEX runs_target ON runs (target_id, number);
CREATE INDEX runs_active ON runs (project_id, number) WHERE state IN ('queued', 'running');
CREATE UNIQUE INDEX runs_one_running_of_target ON runs (target_id) WHERE state = 'running';
CREATE INDEX runs_running ON runs (lease_expires_at) WHERE state = 'running';

CREATE TABLE run_events (
    run_id bigint NOT NULL REFERENCES runs ON DELETE CASCADE,
    sequence integer NOT NULL,
    at timestamptz NOT NULL,
    event json NOT NULL,
    PRIMARY KEY (run_id, sequence)
);

CREATE TABLE run_log (
    run_id bigint NOT NULL REFERENCES runs ON DELETE CASCADE,
    -- The number of the batch that brought the text.
    sequence integer NOT NULL,
    text text NOT NULL,
    PRIMARY KEY (run_id, sequence)
);
