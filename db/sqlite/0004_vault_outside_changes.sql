ALTER TABLE mindmax_vault_config ADD COLUMN outside_generation INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mindmax_vault_notes ADD COLUMN outside_revision INTEGER NOT NULL DEFAULT 0;
ALTER TABLE mindmax_vault_notes ADD COLUMN missing_path TEXT;
ALTER TABLE mindmax_vault_projects ADD COLUMN missing_path TEXT;
ALTER TABLE mindmax_vault_notes ADD COLUMN disk_conflict TEXT NOT NULL DEFAULT ''
    CHECK (disk_conflict IN ('','copy','merge'));
ALTER TABLE mindmax_vault_projects ADD COLUMN was_active INTEGER NOT NULL DEFAULT 0;
