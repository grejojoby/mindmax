ALTER TABLE mindmax_note_versions ADD COLUMN source TEXT NOT NULL DEFAULT ''
    CHECK (source IN ('','outside'));
ALTER TABLE mindmax_note_versions ADD COLUMN captured_at TEXT;

-- Folder revisions include changes accepted by the watcher and the save-conflict
-- baseline. Capture in the same transaction as the note, including its file journal.
CREATE TRIGGER mindmax_folder_history BEFORE UPDATE OF title,schema_version,content ON mindmax_notes
WHEN EXISTS (SELECT 1 FROM mindmax_vault_notes WHERE note_id=OLD.id)
 AND (OLD.title != NEW.title OR OLD.schema_version != NEW.schema_version
      OR (OLD.content != NEW.content AND mm_history_content(OLD.content) != mm_history_content(NEW.content)))
BEGIN
    INSERT INTO mindmax_note_versions(owner_id,workspace_id,note_id,revision,title,schema_version,content,updated_at,source,captured_at)
    SELECT OLD.owner_id,OLD.workspace_id,OLD.id,OLD.revision,OLD.title,OLD.schema_version,OLD.content,OLD.updated_at,
           CASE WHEN outside_revision=OLD.revision THEN 'outside' ELSE '' END, mm_now()
    FROM mindmax_vault_notes WHERE note_id=OLD.id
    ON CONFLICT(owner_id,workspace_id,note_id,revision) DO NOTHING;
END;
