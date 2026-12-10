-- Rebuildable file locations and read baselines for Markdown-backed workspaces.
-- Existing SQLite workspaces have no rows in these tables.
CREATE TABLE mindmax_vault_notes (
    note_id TEXT NOT NULL PRIMARY KEY REFERENCES mindmax_notes(id) ON DELETE CASCADE,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    path TEXT NOT NULL,
    digest BLOB CHECK (digest IS NULL OR length(digest) = 32),
    is_folder INTEGER NOT NULL CHECK (is_folder IN (0,1)),
    is_read_only INTEGER NOT NULL CHECK (is_read_only IN (0,1)),
    duplicate_id INTEGER NOT NULL CHECK (duplicate_id IN (0,1)),
    original_path TEXT,
    UNIQUE (owner_id, workspace_id, path),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES mindmax_notes(owner_id, workspace_id, id)
) STRICT;

CREATE TABLE mindmax_vault_projects (
    project_id TEXT NOT NULL PRIMARY KEY REFERENCES mindmax_projects(id) ON DELETE CASCADE,
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    path TEXT NOT NULL,
    UNIQUE (owner_id, workspace_id, path),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES mindmax_memberships(user_id, workspace_id)
) STRICT;
