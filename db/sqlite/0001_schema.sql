-- Mindmax SQLite schema 0001: the final PostgreSQL schema (after migration 0040) translated by docs/sqlite-port.md.
--
-- Translation rules used throughout:
--   uuid -> TEXT (lowercase canonical form, validated in Go); timestamptz -> TEXT, UTC YYYY-MM-DDTHH:MM:SS.sssZ;
--   boolean -> INTEGER 0/1 with a CHECK; jsonb -> TEXT with CHECK (json_valid(col)); bytea/halfvec -> BLOB;
--   char_length -> length; octet_length(text) -> length(CAST(x AS BLOB)); regex CHECKs -> GLOB with the same rule.
-- The ledger table mindmax_schema_migrations is created by the migration runner, not here.

CREATE TABLE mindmax_users (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    email TEXT NOT NULL UNIQUE,
    password_salt BLOB NOT NULL,
    password_hash BLOB NOT NULL,
    password_iterations INTEGER NOT NULL DEFAULT 600000 CHECK (password_iterations >= 600000 AND password_iterations <= 10000000),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    admin INTEGER NOT NULL DEFAULT 0 CHECK (admin IN (0,1)),
    must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0,1)),
    disabled_at TEXT
) STRICT;

CREATE TABLE mindmax_workspaces (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;

CREATE TABLE mindmax_memberships (
    user_id TEXT NOT NULL REFERENCES mindmax_users(id),
    workspace_id TEXT NOT NULL REFERENCES mindmax_workspaces(id),
    role TEXT NOT NULL CHECK (role = 'owner'),
    PRIMARY KEY (user_id, workspace_id)
) STRICT;

CREATE TABLE mindmax_sessions (
    token_hash BLOB NOT NULL PRIMARY KEY,
    user_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    FOREIGN KEY (user_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;
CREATE INDEX mindmax_sessions_expiry ON mindmax_sessions (expires_at);

CREATE TABLE mindmax_auth_limits (
    action TEXT NOT NULL PRIMARY KEY CHECK (action IN ('setup','login')),
    window_start TEXT NOT NULL,
    attempts INTEGER NOT NULL
) STRICT;

-- PostgreSQL's boolean singleton key becomes INTEGER 1.
CREATE TABLE mindmax_installation (
    singleton INTEGER NOT NULL DEFAULT 1 PRIMARY KEY CHECK (singleton = 1),
    configured INTEGER NOT NULL DEFAULT 0 CHECK (configured IN (0,1))
) STRICT;

CREATE TABLE mindmax_metadata (
    key TEXT NOT NULL PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;

CREATE TABLE mindmax_projects (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL CHECK (length(name) >= 1 AND length(name) <= 200),
    revision INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
    archived_at TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    "position" INTEGER CHECK ("position" IS NULL OR "position" >= 0),
    parent_id TEXT REFERENCES mindmax_projects(id) ON DELETE RESTRICT,
    CONSTRAINT mindmax_projects_not_own_parent CHECK (parent_id IS NULL OR parent_id <> id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;
CREATE INDEX mindmax_projects_children ON mindmax_projects (parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX mindmax_projects_list ON mindmax_projects (owner_id, workspace_id, created_at);

-- mindmax_notes: search_vector is dropped (FTS5 tables and triggers below). edited_by is set by the
-- mindmax_note_editor trigger from mindmax_editor_context (end of file).
-- content is canonical JSON text; schema_version is widened to 1-6.
CREATE TABLE mindmax_notes (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL REFERENCES mindmax_users(id),
    workspace_id TEXT NOT NULL REFERENCES mindmax_workspaces(id),
    title TEXT NOT NULL CHECK (length(title) <= 300),
    schema_version INTEGER NOT NULL CONSTRAINT mindmax_notes_schema_version_check CHECK (schema_version IN (1,2,3,4,5,6)),
    content TEXT NOT NULL CHECK (json_valid(content)),
    revision INTEGER NOT NULL CHECK (revision > 0),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    latest_mutation_id TEXT NOT NULL,
    latest_payload_hash BLOB NOT NULL CHECK (length(latest_payload_hash) = 32),
    parent_id TEXT,
    favorite INTEGER NOT NULL DEFAULT 0 CHECK (favorite IN (0,1)),
    last_viewed_at TEXT,
    deleted_at TEXT,
    project_id TEXT REFERENCES mindmax_projects(id) ON DELETE SET NULL,
    edited_by TEXT,
    icon TEXT,
    is_templates INTEGER NOT NULL DEFAULT 0 CHECK (is_templates IN (0,1)),
    CONSTRAINT mindmax_notes_icon_size CHECK (icon IS NULL OR (length(CAST(icon AS BLOB)) >= 1 AND length(CAST(icon AS BLOB)) <= 64 AND length(icon) <= 16)),
    CONSTRAINT mindmax_notes_not_self_parent CHECK (parent_id IS NULL OR parent_id <> id),
    CONSTRAINT mindmax_notes_templates_top_level CHECK (NOT is_templates OR parent_id IS NULL),
    CONSTRAINT mindmax_notes_owner_identity UNIQUE (owner_id, workspace_id, id),
    CONSTRAINT mindmax_notes_parent_owner FOREIGN KEY (owner_id, workspace_id, parent_id) REFERENCES mindmax_notes(owner_id, workspace_id, id)
) STRICT;
CREATE INDEX mindmax_notes_children ON mindmax_notes (owner_id, workspace_id, parent_id, id);
CREATE INDEX mindmax_notes_favorites ON mindmax_notes (owner_id, workspace_id, id) WHERE favorite;
CREATE UNIQUE INDEX mindmax_notes_one_templates ON mindmax_notes (owner_id, workspace_id) WHERE is_templates;
CREATE INDEX mindmax_notes_owner_page ON mindmax_notes (owner_id, workspace_id, id);
CREATE INDEX mindmax_notes_project ON mindmax_notes (project_id) WHERE deleted_at IS NULL AND project_id IS NOT NULL;
CREATE INDEX mindmax_notes_project_roots ON mindmax_notes (owner_id, workspace_id, project_id) WHERE parent_id IS NULL AND deleted_at IS NULL;
CREATE INDEX mindmax_notes_recent ON mindmax_notes (owner_id, workspace_id, last_viewed_at DESC, id) WHERE last_viewed_at IS NOT NULL;
CREATE INDEX mindmax_notes_trash ON mindmax_notes (owner_id, workspace_id, id) WHERE deleted_at IS NOT NULL;
-- mindmax_notes_search (GIN) is dropped: see mindmax_notes_fts below.

CREATE TABLE mindmax_note_versions (
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    note_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    title TEXT NOT NULL,
    schema_version INTEGER NOT NULL,
    content TEXT NOT NULL CHECK (json_valid(content)),
    updated_at TEXT NOT NULL,
    PRIMARY KEY (owner_id, workspace_id, note_id, revision),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id)
) STRICT;
CREATE INDEX mindmax_note_versions_retention ON mindmax_note_versions (note_id, revision DESC);

CREATE TABLE mindmax_purged_notes (
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    note_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    mutation_id TEXT NOT NULL,
    payload_hash BLOB NOT NULL CHECK (length(payload_hash) = 32),
    freed_bytes INTEGER NOT NULL CHECK (freed_bytes >= 0),
    purged_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (owner_id, workspace_id, note_id)
) STRICT;

CREATE TABLE mindmax_trash_empty_receipts (
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    mutation_id TEXT NOT NULL,
    payload_hash BLOB NOT NULL CHECK (length(payload_hash) = 32),
    deleted INTEGER NOT NULL CHECK (deleted >= 0),
    freed_bytes INTEGER NOT NULL CHECK (freed_bytes >= 0),
    remaining INTEGER NOT NULL CHECK (remaining IN (0,1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (owner_id, workspace_id, mutation_id)
) STRICT;

CREATE TABLE mindmax_attachments (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    note_id TEXT NOT NULL,
    name TEXT NOT NULL CHECK (length(name) >= 1 AND length(name) <= 180),
    media_type TEXT NOT NULL,
    size INTEGER NOT NULL CHECK (size >= 1 AND size <= 26214400),
    -- '^blob-[0-9a-f]{64}$' as GLOB: prefix, total length 69, and only lowercase hex after the prefix.
    storage_key TEXT NOT NULL UNIQUE CHECK (storage_key GLOB 'blob-*' AND length(storage_key) = 69 AND substr(storage_key, 6) NOT GLOB '*[^0-9a-f]*'),
    content_hash BLOB NOT NULL CHECK (length(content_hash) = 32),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id)
) STRICT;
CREATE INDEX mindmax_attachments_note ON mindmax_attachments (owner_id, workspace_id, note_id, id);

-- search_vector is dropped: see mindmax_attachment_text_fts below.
CREATE TABLE mindmax_attachment_text (
    attachment_id TEXT NOT NULL PRIMARY KEY REFERENCES mindmax_attachments(id) ON DELETE CASCADE,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('indexed','empty','unsupported','no_tool','failed','over_budget')),
    extractor TEXT NOT NULL DEFAULT '' CHECK (length(extractor) <= 40),
    chars INTEGER NOT NULL DEFAULT 0 CHECK (chars >= 0 AND chars <= 1000000),
    body TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 1000000),
    extracted_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;
CREATE INDEX mindmax_attachment_text_scope ON mindmax_attachment_text (owner_id, workspace_id);

CREATE TABLE mindmax_shares (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    note_id TEXT NOT NULL,
    recipient_id TEXT REFERENCES mindmax_users(id),
    link_hash BLOB UNIQUE CHECK (link_hash IS NULL OR length(link_hash) = 32),
    include_children INTEGER NOT NULL DEFAULT 0 CHECK (include_children IN (0,1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    revoked_at TEXT,
    can_edit INTEGER NOT NULL DEFAULT 0 CHECK (can_edit IN (0,1)),
    -- exactly one of recipient_id and link_hash (PostgreSQL: (recipient_id IS NULL) <> (link_hash IS NULL)).
    CONSTRAINT mindmax_shares_check CHECK ((recipient_id IS NULL) <> (link_hash IS NULL)),
    CONSTRAINT mindmax_shares_check1 CHECK (recipient_id IS NULL OR recipient_id <> owner_id),
    CONSTRAINT mindmax_shares_edit_person CHECK (NOT can_edit OR recipient_id IS NOT NULL),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id)
) STRICT;
CREATE INDEX mindmax_shares_note ON mindmax_shares (owner_id, workspace_id, note_id) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX mindmax_shares_one_per_person ON mindmax_shares (note_id, recipient_id) WHERE revoked_at IS NULL AND recipient_id IS NOT NULL;
CREATE INDEX mindmax_shares_recipient ON mindmax_shares (recipient_id) WHERE revoked_at IS NULL;

CREATE TABLE mindmax_project_shares (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    project_id TEXT NOT NULL REFERENCES mindmax_projects(id) ON DELETE CASCADE,
    recipient_id TEXT NOT NULL REFERENCES mindmax_users(id),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    revoked_at TEXT,
    CONSTRAINT mindmax_project_shares_check CHECK (recipient_id <> owner_id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;
CREATE UNIQUE INDEX mindmax_project_shares_one_per_person ON mindmax_project_shares (project_id, recipient_id) WHERE revoked_at IS NULL;
CREATE INDEX mindmax_project_shares_recipient ON mindmax_project_shares (recipient_id) WHERE revoked_at IS NULL;

CREATE TABLE mindmax_sync_counters (
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    current_cursor INTEGER NOT NULL CHECK (current_cursor >= 0),
    floor_cursor INTEGER NOT NULL DEFAULT 0 CHECK (floor_cursor >= 0),
    PRIMARY KEY (owner_id, workspace_id)
) STRICT;

CREATE TABLE mindmax_sync_changes (
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    "cursor" INTEGER NOT NULL CHECK ("cursor" > 0),
    note_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('upsert','trash')),
    revision INTEGER NOT NULL CHECK (revision > 0),
    purged INTEGER NOT NULL DEFAULT 0 CHECK (purged IN (0,1)),
    recorded_at TEXT,
    PRIMARY KEY (owner_id, workspace_id, "cursor")
) STRICT;
CREATE INDEX mindmax_sync_changes_purged ON mindmax_sync_changes (recorded_at) WHERE purged;

CREATE TABLE mindmax_embedding_queue (
    note_id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    enqueued_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    not_before TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 300)
) STRICT;
CREATE INDEX mindmax_embedding_queue_due ON mindmax_embedding_queue (not_before, enqueued_at);

-- embedding is a little-endian float32 BLOB (halfvec in PostgreSQL). The vector_dims CHECK (1..8192) becomes a byte
-- length check: a multiple of 4 between 4 and 32768 bytes. Scoring runs in Go.
CREATE TABLE mindmax_note_chunks (
    note_id TEXT NOT NULL,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    chunk_index INTEGER NOT NULL CHECK (chunk_index >= 0),
    content_hash BLOB NOT NULL CHECK (length(content_hash) = 32),
    text TEXT NOT NULL,
    model TEXT NOT NULL CHECK (length(model) >= 1 AND length(model) <= 100),
    embedding BLOB NOT NULL CONSTRAINT mindmax_note_chunks_embedding_check CHECK (length(embedding) >= 4 AND length(embedding) <= 32768 AND length(embedding) % 4 = 0),
    note_revision INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (note_id, chunk_index),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id) ON DELETE CASCADE
) STRICT;
CREATE INDEX mindmax_note_chunks_scope ON mindmax_note_chunks (owner_id, workspace_id, model);

CREATE TABLE mindmax_meetings (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    title TEXT NOT NULL CHECK (length(title) >= 1 AND length(title) <= 300),
    source TEXT NOT NULL CHECK (source IN ('recording','upload','native')),
    parts TEXT CHECK (parts IS NULL OR json_valid(parts)),
    audio_bytes INTEGER NOT NULL DEFAULT 0 CHECK (audio_bytes >= 0),
    duration_seconds REAL,
    transcript TEXT CHECK (transcript IS NULL OR json_valid(transcript)),
    minutes TEXT CHECK (minutes IS NULL OR json_valid(minutes)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    note_id TEXT,
    timezone TEXT NOT NULL DEFAULT 'UTC' CHECK (length(timezone) <= 64),
    minutes_note_id TEXT,
    minutes_note_revision INTEGER,
    results_hash BLOB,
    transcribed_at TEXT,
    keep_audio INTEGER NOT NULL DEFAULT 0 CHECK (keep_audio IN (0,1)),
    audio_deleted_at TEXT,
    transcript_revision INTEGER NOT NULL DEFAULT 0 CHECK (transcript_revision >= 0),
    transcript_original TEXT CHECK (transcript_original IS NULL OR json_valid(transcript_original)),
    minutes_transcript_revision INTEGER,
    minutes_note_fingerprint BLOB,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id),
    CONSTRAINT mindmax_meetings_note FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id),
    CONSTRAINT mindmax_meetings_minutes_note FOREIGN KEY (owner_id, workspace_id, minutes_note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id)
) STRICT;
CREATE INDEX mindmax_meetings_audio_expiry ON mindmax_meetings (transcribed_at) WHERE audio_deleted_at IS NULL AND transcribed_at IS NOT NULL AND NOT keep_audio;
CREATE INDEX mindmax_meetings_list ON mindmax_meetings (owner_id, workspace_id, created_at DESC, id);
CREATE INDEX mindmax_meetings_note ON mindmax_meetings (owner_id, workspace_id, note_id);

CREATE TABLE mindmax_meeting_chunks (
    meeting_id TEXT NOT NULL REFERENCES mindmax_meetings(id) ON DELETE CASCADE,
    part INTEGER NOT NULL CHECK (part >= 0 AND part <= 49),
    idx INTEGER NOT NULL CHECK (idx >= 0 AND idx <= 19999),
    size INTEGER NOT NULL CHECK (size >= 1 AND size <= 8388608),
    sha256 BLOB NOT NULL CHECK (length(sha256) = 32),
    PRIMARY KEY (meeting_id, part, idx)
) STRICT;

CREATE TABLE mindmax_meeting_jobs (
    id TEXT NOT NULL PRIMARY KEY,
    meeting_id TEXT NOT NULL REFERENCES mindmax_meetings(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('transcribe','minutes')),
    language TEXT NOT NULL DEFAULT 'en' CHECK (language IN ('en','hi','hinglish')),
    state TEXT NOT NULL CHECK (state IN ('queued','running','done','failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    lease_until TEXT,
    error_code TEXT,
    error_message TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
) STRICT;
CREATE UNIQUE INDEX mindmax_meeting_jobs_active ON mindmax_meeting_jobs (meeting_id) WHERE state IN ('queued','running');
CREATE INDEX mindmax_meeting_jobs_claim ON mindmax_meeting_jobs (created_at) WHERE state IN ('queued','running');
CREATE INDEX mindmax_meeting_jobs_latest ON mindmax_meeting_jobs (meeting_id, created_at DESC);

-- language regex '^(auto|[a-z]{2})$' becomes: 'auto', or exactly two characters, none outside a-z.
CREATE TABLE mindmax_meeting_settings (
    workspace_id TEXT NOT NULL PRIMARY KEY REFERENCES mindmax_workspaces(id),
    base_url TEXT NOT NULL CHECK (length(base_url) >= 1 AND length(base_url) <= 300),
    api_key_ciphertext BLOB,
    transcription_model TEXT NOT NULL CHECK (length(transcription_model) >= 1 AND length(transcription_model) <= 100),
    summary_model TEXT NOT NULL DEFAULT '' CHECK (length(summary_model) <= 100),
    language TEXT NOT NULL DEFAULT 'auto' CHECK (language = 'auto' OR (length(language) = 2 AND language NOT GLOB '*[^a-z]*')),
    consent_audio INTEGER NOT NULL DEFAULT 0 CHECK (consent_audio IN (0,1)),
    consent_text INTEGER NOT NULL DEFAULT 0 CHECK (consent_text IN (0,1)),
    updated_by TEXT NOT NULL,
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    embedding_model TEXT NOT NULL DEFAULT '' CHECK (length(embedding_model) <= 100),
    consent_embeddings INTEGER NOT NULL DEFAULT 0 CHECK (consent_embeddings IN (0,1)),
    budget_audio_minutes INTEGER CHECK (budget_audio_minutes IS NULL OR (budget_audio_minutes >= 0 AND budget_audio_minutes <= 1000000)),
    budget_text_requests INTEGER CHECK (budget_text_requests IS NULL OR (budget_text_requests >= 0 AND budget_text_requests <= 1000000)),
    budget_embedding_chars INTEGER CHECK (budget_embedding_chars IS NULL OR (budget_embedding_chars >= 0 AND budget_embedding_chars <= 1000000000000)),
    consent_ask INTEGER NOT NULL DEFAULT 0 CHECK (consent_ask IN (0,1)),
    audio_retention_days INTEGER DEFAULT 30 CHECK (audio_retention_days IS NULL OR (audio_retention_days >= 0 AND audio_retention_days <= 3650)),
    speech_provider TEXT NOT NULL DEFAULT 'fastrouter' CHECK (speech_provider IN ('fastrouter','sarvam')),
    sarvam_key_ciphertext BLOB,
    sarvam_model TEXT NOT NULL DEFAULT 'saaras:v4' CHECK (length(sarvam_model) >= 1 AND length(sarvam_model) <= 60),
    sarvam_mode TEXT NOT NULL DEFAULT 'transcribe' CHECK (sarvam_mode IN ('transcribe','codemix','translit','verbatim')),
    consent_agents INTEGER NOT NULL DEFAULT 0 CHECK (consent_agents IN (0,1)),
    text_provider TEXT NOT NULL DEFAULT 'router' CHECK (text_provider IN ('router','anthropic')),
    anthropic_key_ciphertext BLOB,
    anthropic_model TEXT NOT NULL DEFAULT 'claude-sonnet-5-5' CHECK (length(anthropic_model) >= 1 AND length(anthropic_model) <= 100)
) STRICT;

-- month was a date: stored as 'YYYY-MM-DD' text.
CREATE TABLE mindmax_ai_usage (
    workspace_id TEXT NOT NULL REFERENCES mindmax_workspaces(id),
    month TEXT NOT NULL,
    capability TEXT NOT NULL CHECK (capability IN ('audio','text','embedding')),
    units INTEGER NOT NULL DEFAULT 0 CHECK (units >= 0),
    requests INTEGER NOT NULL DEFAULT 0 CHECK (requests >= 0),
    PRIMARY KEY (workspace_id, month, capability)
) STRICT;

CREATE TABLE mindmax_agent_proposals (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    request TEXT NOT NULL CHECK (length(request) >= 1 AND length(request) <= 2000),
    summary TEXT NOT NULL DEFAULT '' CHECK (length(summary) <= 4000),
    operations TEXT NOT NULL CHECK (json_valid(operations)),
    state TEXT NOT NULL CHECK (state IN ('pending','applied','undone','discarded')),
    undo TEXT CHECK (undo IS NULL OR json_valid(undo)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    expires_at TEXT NOT NULL,
    applied_at TEXT,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;
CREATE INDEX mindmax_agent_proposals_list ON mindmax_agent_proposals (owner_id, workspace_id, created_at DESC);

CREATE TABLE mindmax_agent_runs (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    request TEXT NOT NULL CHECK (length(request) >= 1 AND length(request) <= 2000),
    context_note_id TEXT,
    state TEXT NOT NULL CHECK (state IN ('running','done','failed','cancelled')),
    steps TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(steps)),
    model_calls INTEGER NOT NULL DEFAULT 0,
    tool_calls INTEGER NOT NULL DEFAULT 0,
    error_code TEXT,
    error_message TEXT CHECK (length(error_message) <= 300),
    proposal_id TEXT REFERENCES mindmax_agent_proposals(id) ON DELETE SET NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    finished_at TEXT,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;
CREATE INDEX mindmax_agent_runs_list ON mindmax_agent_runs (owner_id, workspace_id, created_at DESC);
CREATE UNIQUE INDEX mindmax_agent_runs_one_running ON mindmax_agent_runs (owner_id, workspace_id) WHERE state = 'running';

-- last_commit regex '^[0-9a-f]{40,64}$' becomes length 40..64 with no character outside 0-9a-f.
CREATE TABLE mindmax_git_sync (
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    repo_url TEXT NOT NULL CHECK (length(repo_url) >= 1 AND length(repo_url) <= 500),
    branch TEXT NOT NULL CHECK (length(branch) >= 1 AND length(branch) <= 100),
    directory TEXT NOT NULL CHECK (length(directory) >= 1 AND length(directory) <= 100),
    username TEXT NOT NULL DEFAULT '' CHECK (length(username) <= 100),
    token_sealed BLOB,
    interval_minutes INTEGER NOT NULL DEFAULT 60 CHECK (interval_minutes = 0 OR (interval_minutes >= 15 AND interval_minutes <= 10080)),
    paused INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0,1)),
    last_run_at TEXT,
    last_success_at TEXT,
    last_error TEXT NOT NULL DEFAULT '' CHECK (length(last_error) <= 1000),
    last_commit TEXT NOT NULL DEFAULT '' CHECK (last_commit = '' OR (length(last_commit) >= 40 AND length(last_commit) <= 64 AND last_commit NOT GLOB '*[^0-9a-f]*')),
    last_report TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(last_report)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    PRIMARY KEY (owner_id, workspace_id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;

CREATE TABLE mindmax_imports (
    id TEXT NOT NULL PRIMARY KEY,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    source_name TEXT NOT NULL CHECK (length(source_name) >= 1 AND length(source_name) <= 300),
    kind TEXT NOT NULL CHECK (kind IN ('markdown','native','notion')),
    state TEXT NOT NULL CHECK (state IN ('running','done','failed','rolled-back')),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    report TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(report)),
    report_note_id TEXT,
    project_id TEXT REFERENCES mindmax_projects(id) ON DELETE SET NULL,
    created_project INTEGER NOT NULL DEFAULT 0 CHECK (created_project IN (0,1)),
    UNIQUE (owner_id, workspace_id, id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;

CREATE TABLE mindmax_import_items (
    import_id TEXT NOT NULL REFERENCES mindmax_imports(id) ON DELETE CASCADE,
    idx INTEGER NOT NULL CHECK (idx >= 0),
    path TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT '',
    folder INTEGER NOT NULL CHECK (folder IN (0,1)),
    parent_idx INTEGER NOT NULL,
    note_id TEXT,
    converted INTEGER NOT NULL DEFAULT 0 CHECK (converted IN (0,1)),
    warnings TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(warnings)),
    PRIMARY KEY (import_id, idx)
) STRICT;
CREATE INDEX mindmax_import_items_note ON mindmax_import_items (note_id) WHERE note_id IS NOT NULL;

-- ---------------------------------------------------------------------------------------------------------------
-- Sync feed triggers (mindmax_record_note_change / mindmax_record_note_purge).
-- SQLite triggers have no RETURNING, so the counter is bumped by an upsert and the change row reads it back; the
-- single writer connection makes the two statements atomic with the note write.
-- ---------------------------------------------------------------------------------------------------------------
CREATE TRIGGER mindmax_note_changes_insert AFTER INSERT ON mindmax_notes
BEGIN
    INSERT INTO mindmax_sync_counters (owner_id, workspace_id, current_cursor) VALUES (NEW.owner_id, NEW.workspace_id, 1)
        ON CONFLICT (owner_id, workspace_id) DO UPDATE SET current_cursor = current_cursor + 1;
    INSERT INTO mindmax_sync_changes (owner_id, workspace_id, "cursor", note_id, kind, revision)
        SELECT NEW.owner_id, NEW.workspace_id, current_cursor, NEW.id, CASE WHEN NEW.deleted_at IS NULL THEN 'upsert' ELSE 'trash' END, NEW.revision
        FROM mindmax_sync_counters WHERE owner_id = NEW.owner_id AND workspace_id = NEW.workspace_id;
END;

-- View timestamps and idempotent updates emit nothing: the WHEN lists the same columns as the plpgsql ROW comparison.
CREATE TRIGGER mindmax_note_changes_update AFTER UPDATE ON mindmax_notes
WHEN OLD.title IS NOT NEW.title OR OLD.schema_version IS NOT NEW.schema_version OR OLD.content IS NOT NEW.content
  OR OLD.revision IS NOT NEW.revision OR OLD.parent_id IS NOT NEW.parent_id OR OLD.favorite IS NOT NEW.favorite
  OR OLD.deleted_at IS NOT NEW.deleted_at
BEGIN
    INSERT INTO mindmax_sync_counters (owner_id, workspace_id, current_cursor) VALUES (NEW.owner_id, NEW.workspace_id, 1)
        ON CONFLICT (owner_id, workspace_id) DO UPDATE SET current_cursor = current_cursor + 1;
    INSERT INTO mindmax_sync_changes (owner_id, workspace_id, "cursor", note_id, kind, revision)
        SELECT NEW.owner_id, NEW.workspace_id, current_cursor, NEW.id, CASE WHEN NEW.deleted_at IS NULL THEN 'upsert' ELSE 'trash' END, NEW.revision
        FROM mindmax_sync_counters WHERE owner_id = NEW.owner_id AND workspace_id = NEW.workspace_id;
END;

CREATE TRIGGER mindmax_note_purges AFTER DELETE ON mindmax_notes
BEGIN
    INSERT INTO mindmax_sync_counters (owner_id, workspace_id, current_cursor) VALUES (OLD.owner_id, OLD.workspace_id, 1)
        ON CONFLICT (owner_id, workspace_id) DO UPDATE SET current_cursor = current_cursor + 1;
    INSERT INTO mindmax_sync_changes (owner_id, workspace_id, "cursor", note_id, kind, revision, purged, recorded_at)
        SELECT OLD.owner_id, OLD.workspace_id, current_cursor, OLD.id, 'trash', OLD.revision + 1, 1, strftime('%Y-%m-%dT%H:%M:%fZ','now')
        FROM mindmax_sync_counters WHERE owner_id = OLD.owner_id AND workspace_id = OLD.workspace_id;
END;

-- ---------------------------------------------------------------------------------------------------------------
-- Embedding queue (mindmax_enqueue_embedding): enqueue on insert and on a change of content, title or deleted_at;
-- a re-enqueue resets the retry state.
-- ---------------------------------------------------------------------------------------------------------------
CREATE TRIGGER mindmax_notes_enqueue_embedding_insert AFTER INSERT ON mindmax_notes
BEGIN
    INSERT INTO mindmax_embedding_queue (note_id, owner_id, workspace_id) VALUES (NEW.id, NEW.owner_id, NEW.workspace_id)
        ON CONFLICT (note_id) DO UPDATE SET enqueued_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'), not_before = strftime('%Y-%m-%dT%H:%M:%fZ','now'), attempts = 0, last_error = '';
END;

CREATE TRIGGER mindmax_notes_enqueue_embedding_update AFTER UPDATE ON mindmax_notes
WHEN OLD.content IS NOT NEW.content OR OLD.title IS NOT NEW.title OR OLD.deleted_at IS NOT NEW.deleted_at
BEGIN
    INSERT INTO mindmax_embedding_queue (note_id, owner_id, workspace_id) VALUES (NEW.id, NEW.owner_id, NEW.workspace_id)
        ON CONFLICT (note_id) DO UPDATE SET enqueued_at = strftime('%Y-%m-%dT%H:%M:%fZ','now'), not_before = strftime('%Y-%m-%dT%H:%M:%fZ','now'), attempts = 0, last_error = '';
END;

-- ---------------------------------------------------------------------------------------------------------------
-- Full-text search. Plain FTS5 tables (no external content). Each source has two tables queried together: _fts
-- (unicode61, keeps Devanagari words and matras whole) and _fts_en (porter stemming). They replace the generated
-- 'simple' || 'english' tsvector columns. A live note has a row; a trashed note has none.
-- The FTS rowid is NOT the source table's implicit rowid: both sources have TEXT primary keys, and VACUUM may renumber
-- the rowids of such tables, which would silently mismatch the index. The *_search_keys tables give each source row a
-- stable INTEGER id instead. Queries join fts.rowid = keys.id AND keys.note_id = n.id.
-- mm_note_text() is a Go function registered by internal/database on every connection.
-- ---------------------------------------------------------------------------------------------------------------
CREATE TABLE mindmax_notes_search_keys (
    id INTEGER PRIMARY KEY,
    note_id TEXT NOT NULL UNIQUE REFERENCES mindmax_notes(id) ON DELETE CASCADE
) STRICT;
CREATE VIRTUAL TABLE mindmax_notes_fts USING fts5(title, body, tokenize = 'unicode61 remove_diacritics 0');
CREATE VIRTUAL TABLE mindmax_notes_fts_en USING fts5(title, body, tokenize = 'porter unicode61 remove_diacritics 0');

CREATE TRIGGER mindmax_notes_fts_insert AFTER INSERT ON mindmax_notes WHEN NEW.deleted_at IS NULL
BEGIN
    INSERT OR IGNORE INTO mindmax_notes_search_keys (note_id) VALUES (NEW.id);
    INSERT INTO mindmax_notes_fts (rowid, title, body) SELECT id, NEW.title, mm_note_text(NEW.content) FROM mindmax_notes_search_keys WHERE note_id = NEW.id;
    INSERT INTO mindmax_notes_fts_en (rowid, title, body) SELECT id, NEW.title, mm_note_text(NEW.content) FROM mindmax_notes_search_keys WHERE note_id = NEW.id;
END;

CREATE TRIGGER mindmax_notes_fts_update AFTER UPDATE OF title, content, deleted_at ON mindmax_notes
BEGIN
    INSERT OR IGNORE INTO mindmax_notes_search_keys (note_id) VALUES (NEW.id);
    DELETE FROM mindmax_notes_fts WHERE rowid = (SELECT id FROM mindmax_notes_search_keys WHERE note_id = OLD.id);
    DELETE FROM mindmax_notes_fts_en WHERE rowid = (SELECT id FROM mindmax_notes_search_keys WHERE note_id = OLD.id);
    INSERT INTO mindmax_notes_fts (rowid, title, body) SELECT id, NEW.title, mm_note_text(NEW.content) FROM mindmax_notes_search_keys WHERE note_id = NEW.id AND NEW.deleted_at IS NULL;
    INSERT INTO mindmax_notes_fts_en (rowid, title, body) SELECT id, NEW.title, mm_note_text(NEW.content) FROM mindmax_notes_search_keys WHERE note_id = NEW.id AND NEW.deleted_at IS NULL;
END;

-- BEFORE DELETE, so the FTS rows go while the key row still exists (the key's ON DELETE CASCADE may run before an AFTER trigger).
CREATE TRIGGER mindmax_notes_fts_delete BEFORE DELETE ON mindmax_notes
BEGIN
    DELETE FROM mindmax_notes_fts WHERE rowid = (SELECT id FROM mindmax_notes_search_keys WHERE note_id = OLD.id);
    DELETE FROM mindmax_notes_fts_en WHERE rowid = (SELECT id FROM mindmax_notes_search_keys WHERE note_id = OLD.id);
END;

-- Attachment text: only status = 'indexed' rows are searchable. Keyed the same way as notes.
CREATE TABLE mindmax_attachment_text_search_keys (
    id INTEGER PRIMARY KEY,
    attachment_id TEXT NOT NULL UNIQUE REFERENCES mindmax_attachment_text(attachment_id) ON DELETE CASCADE
) STRICT;
CREATE VIRTUAL TABLE mindmax_attachment_text_fts USING fts5(body, tokenize = 'unicode61 remove_diacritics 0');
CREATE VIRTUAL TABLE mindmax_attachment_text_fts_en USING fts5(body, tokenize = 'porter unicode61 remove_diacritics 0');

CREATE TRIGGER mindmax_attachment_text_fts_insert AFTER INSERT ON mindmax_attachment_text WHEN NEW.status = 'indexed'
BEGIN
    INSERT OR IGNORE INTO mindmax_attachment_text_search_keys (attachment_id) VALUES (NEW.attachment_id);
    INSERT INTO mindmax_attachment_text_fts (rowid, body) SELECT id, NEW.body FROM mindmax_attachment_text_search_keys WHERE attachment_id = NEW.attachment_id;
    INSERT INTO mindmax_attachment_text_fts_en (rowid, body) SELECT id, NEW.body FROM mindmax_attachment_text_search_keys WHERE attachment_id = NEW.attachment_id;
END;

CREATE TRIGGER mindmax_attachment_text_fts_update AFTER UPDATE OF body, status ON mindmax_attachment_text
BEGIN
    INSERT OR IGNORE INTO mindmax_attachment_text_search_keys (attachment_id) VALUES (NEW.attachment_id);
    DELETE FROM mindmax_attachment_text_fts WHERE rowid = (SELECT id FROM mindmax_attachment_text_search_keys WHERE attachment_id = OLD.attachment_id);
    DELETE FROM mindmax_attachment_text_fts_en WHERE rowid = (SELECT id FROM mindmax_attachment_text_search_keys WHERE attachment_id = OLD.attachment_id);
    INSERT INTO mindmax_attachment_text_fts (rowid, body) SELECT id, NEW.body FROM mindmax_attachment_text_search_keys WHERE attachment_id = NEW.attachment_id AND NEW.status = 'indexed';
    INSERT INTO mindmax_attachment_text_fts_en (rowid, body) SELECT id, NEW.body FROM mindmax_attachment_text_search_keys WHERE attachment_id = NEW.attachment_id AND NEW.status = 'indexed';
END;

CREATE TRIGGER mindmax_attachment_text_fts_delete BEFORE DELETE ON mindmax_attachment_text
BEGIN
    DELETE FROM mindmax_attachment_text_fts WHERE rowid = (SELECT id FROM mindmax_attachment_text_search_keys WHERE attachment_id = OLD.attachment_id);
    DELETE FROM mindmax_attachment_text_fts_en WHERE rowid = (SELECT id FROM mindmax_attachment_text_search_keys WHERE attachment_id = OLD.attachment_id);
END;

-- ---------------------------------------------------------------------------------------------------------------
-- edited_by (mindmax_note_editor). PostgreSQL read set_config('mindmax.editor', ..., true) inside the transaction. Here
-- the shared save INSERT OR REPLACEs the single context row before its UPDATE and DELETEs it after, in the same write
-- transaction; under the single writer this is equivalent. A missing row gives NULL, like NULLIF(current_setting, '').
-- The nested UPDATE sets only edited_by, so the sync (WHEN lists other columns), embedding (WHEN) and FTS
-- (UPDATE OF title, content, deleted_at) triggers do not fire again, and recursive triggers are off.
-- ---------------------------------------------------------------------------------------------------------------
CREATE TABLE mindmax_editor_context (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    editor TEXT NOT NULL
) STRICT;

CREATE TRIGGER mindmax_note_editor AFTER UPDATE OF revision ON mindmax_notes
WHEN OLD.revision IS NOT NEW.revision
BEGIN
    UPDATE mindmax_notes SET edited_by = (SELECT editor FROM mindmax_editor_context WHERE singleton = 1) WHERE rowid = NEW.rowid;
END;
