-- Notes may now contain tables and meeting blocks (schema version 2). Version 1
-- stays valid for every note without them; old clients refuse version 2 content.
ALTER TABLE public.mindmax_notes DROP CONSTRAINT mindmax_notes_schema_version_check;
ALTER TABLE public.mindmax_notes ADD CONSTRAINT mindmax_notes_schema_version_check CHECK (schema_version IN (1, 2));

-- A meeting belongs to the note that holds its block; its minutes are a child note.
ALTER TABLE public.mindmax_meetings
    ADD COLUMN note_id uuid,
    ADD COLUMN timezone text NOT NULL DEFAULT 'UTC' CHECK (char_length(timezone) <= 64),
    ADD COLUMN minutes_note_id uuid,
    ADD COLUMN minutes_note_revision bigint,
    ADD COLUMN results_hash bytea;
ALTER TABLE public.mindmax_meetings DROP CONSTRAINT mindmax_meetings_source_check;
ALTER TABLE public.mindmax_meetings ADD CONSTRAINT mindmax_meetings_source_check CHECK (source IN ('recording','upload','native'));
ALTER TABLE public.mindmax_meetings
    ADD CONSTRAINT mindmax_meetings_note FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES public.mindmax_notes(owner_id, workspace_id, id),
    ADD CONSTRAINT mindmax_meetings_minutes_note FOREIGN KEY (owner_id, workspace_id, minutes_note_id) REFERENCES public.mindmax_notes(owner_id, workspace_id, id);
CREATE INDEX mindmax_meetings_note ON public.mindmax_meetings(owner_id, workspace_id, note_id);
