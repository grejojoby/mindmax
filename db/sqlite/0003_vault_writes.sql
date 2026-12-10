CREATE TABLE mindmax_vault_config (
    singleton INTEGER PRIMARY KEY CHECK (singleton=1),
    owner_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    folder TEXT NOT NULL,
    journal_namespace TEXT NOT NULL,
    committed_operation TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (owner_id,workspace_id) REFERENCES mindmax_memberships(user_id,workspace_id)
) STRICT;

CREATE TABLE mindmax_vault_pending (
    kind TEXT NOT NULL,
    id TEXT NOT NULL,
    rename INTEGER NOT NULL DEFAULT 0,
    rewrite INTEGER NOT NULL DEFAULT 0,
    removed_path TEXT,
    base_content TEXT,
    base_title TEXT,
    PRIMARY KEY(kind,id)
) STRICT;

CREATE TRIGGER mindmax_vault_note_create AFTER INSERT ON mindmax_notes
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,rewrite) VALUES('note',new.id,1);
END;

CREATE TRIGGER mindmax_vault_note_update AFTER UPDATE OF title,content,parent_id,project_id,icon,is_templates,deleted_at,latest_mutation_id ON mindmax_notes
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
AND (old.title IS NOT new.title OR old.content IS NOT new.content OR old.parent_id IS NOT new.parent_id
     OR old.project_id IS NOT new.project_id OR old.icon IS NOT new.icon OR old.deleted_at IS NOT new.deleted_at
     OR old.is_templates IS NOT new.is_templates OR old.latest_mutation_id IS NOT new.latest_mutation_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,rename,rewrite,base_content,base_title)
    VALUES('note',new.id,old.title IS NOT new.title,
        old.title IS NOT new.title OR old.content IS NOT new.content OR old.is_templates IS NOT new.is_templates OR old.icon IS NOT new.icon OR (old.deleted_at IS NULL AND new.deleted_at IS NULL AND old.latest_mutation_id IS NOT new.latest_mutation_id),old.content,old.title)
    ON CONFLICT(kind,id) DO UPDATE SET base_content=coalesce(base_content,excluded.base_content),base_title=coalesce(base_title,excluded.base_title),rename=max(rename,excluded.rename),rewrite=max(rewrite,excluded.rewrite);
END;

CREATE TRIGGER mindmax_vault_note_delete BEFORE DELETE ON mindmax_notes
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=old.owner_id AND c.workspace_id=old.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,removed_path)
    VALUES('note',old.id,(SELECT path FROM mindmax_vault_notes WHERE note_id=old.id))
    ON CONFLICT(kind,id) DO UPDATE SET removed_path=excluded.removed_path;
END;

CREATE TRIGGER mindmax_vault_project_create AFTER INSERT ON mindmax_projects
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id) VALUES('project',new.id);
END;

CREATE TRIGGER mindmax_vault_project_update AFTER UPDATE OF name,parent_id ON mindmax_projects
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
AND (old.name IS NOT new.name OR old.parent_id IS NOT new.parent_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,rename) VALUES('project',new.id,old.name IS NOT new.name)
    ON CONFLICT(kind,id) DO UPDATE SET rename=max(rename,excluded.rename);
END;

CREATE TRIGGER mindmax_vault_project_delete BEFORE DELETE ON mindmax_projects
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=old.owner_id AND c.workspace_id=old.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,removed_path)
    VALUES('project',old.id,(SELECT path FROM mindmax_vault_projects WHERE project_id=old.id))
    ON CONFLICT(kind,id) DO UPDATE SET removed_path=excluded.removed_path;
END;

CREATE TABLE mindmax_vault_attachments (
    attachment_id TEXT PRIMARY KEY REFERENCES mindmax_attachments(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    panel_order INTEGER NOT NULL
) STRICT;

CREATE TRIGGER mindmax_vault_attachment_create AFTER INSERT ON mindmax_attachments
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,rewrite) VALUES('note',new.note_id,1)
    ON CONFLICT(kind,id) DO UPDATE SET rewrite=1;
END;

CREATE TRIGGER mindmax_vault_attachment_delete BEFORE DELETE ON mindmax_attachments
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=old.owner_id AND c.workspace_id=old.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,removed_path)
    VALUES('attachment',old.id,(SELECT path FROM mindmax_vault_attachments WHERE attachment_id=old.id))
    ON CONFLICT(kind,id) DO UPDATE SET removed_path=excluded.removed_path;
    INSERT INTO mindmax_vault_pending(kind,id,rewrite) VALUES('note',old.note_id,1)
    ON CONFLICT(kind,id) DO UPDATE SET rewrite=1;
END;

-- Meeting results and original audio chunks are portable assets of their note.
CREATE TABLE mindmax_vault_meetings (
    meeting_id TEXT PRIMARY KEY REFERENCES mindmax_meetings(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    digest BLOB NOT NULL CHECK (length(digest)=32)
) STRICT;

CREATE TRIGGER mindmax_vault_meeting_create AFTER INSERT ON mindmax_meetings
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id) VALUES('meeting',new.id) ON CONFLICT(kind,id) DO NOTHING;
END;

CREATE TRIGGER mindmax_vault_meeting_update AFTER UPDATE ON mindmax_meetings
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=new.owner_id AND c.workspace_id=new.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id) VALUES('meeting',new.id) ON CONFLICT(kind,id) DO NOTHING;
END;

CREATE TRIGGER mindmax_vault_meeting_delete BEFORE DELETE ON mindmax_meetings
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c WHERE c.owner_id=old.owner_id AND c.workspace_id=old.workspace_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id,removed_path)
    VALUES('meeting',old.id,(SELECT path FROM mindmax_vault_meetings WHERE meeting_id=old.id))
    ON CONFLICT(kind,id) DO UPDATE SET removed_path=excluded.removed_path;
END;

CREATE TRIGGER mindmax_vault_meeting_chunk AFTER INSERT ON mindmax_meeting_chunks
WHEN EXISTS (SELECT 1 FROM mindmax_vault_config c JOIN mindmax_meetings m
    ON m.owner_id=c.owner_id AND m.workspace_id=c.workspace_id WHERE m.id=new.meeting_id)
BEGIN
    INSERT INTO mindmax_vault_pending(kind,id) VALUES('meeting',new.meeting_id) ON CONFLICT(kind,id) DO NOTHING;
END;

CREATE TABLE mindmax_vault_link_warnings (
    note_id TEXT PRIMARY KEY REFERENCES mindmax_notes(id) ON DELETE CASCADE,
    reason TEXT NOT NULL
) STRICT;
