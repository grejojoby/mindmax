ALTER TABLE public.mindmax_notes ADD COLUMN deleted_at timestamptz;
CREATE INDEX mindmax_notes_trash ON public.mindmax_notes(owner_id,workspace_id,id) WHERE deleted_at IS NOT NULL;
CREATE TABLE public.mindmax_note_versions (
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    note_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    title text NOT NULL,
    schema_version integer NOT NULL,
    content jsonb NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY(owner_id,workspace_id,note_id,revision),
    FOREIGN KEY(owner_id,workspace_id,note_id) REFERENCES public.mindmax_notes(owner_id,workspace_id,id)
);
CREATE INDEX mindmax_note_versions_retention ON public.mindmax_note_versions(note_id,revision DESC);
