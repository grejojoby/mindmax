-- A durable manifest for folder imports. One row per import and one per planned note, so a
-- crashed import can resume without duplicating notes and a bad import can be rolled back
-- by trashing exactly the notes it created.
CREATE TABLE public.mindmax_imports (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    source_name text NOT NULL CHECK (char_length(source_name) BETWEEN 1 AND 300),
    kind text NOT NULL CHECK (kind IN ('markdown')),
    state text NOT NULL CHECK (state IN ('running', 'done', 'failed', 'rolled-back')),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    report jsonb NOT NULL DEFAULT '{}'::jsonb,
    report_note_id uuid,
    UNIQUE (owner_id, workspace_id, id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
CREATE TABLE public.mindmax_import_items (
    import_id uuid NOT NULL REFERENCES public.mindmax_imports(id) ON DELETE CASCADE,
    idx integer NOT NULL CHECK (idx >= 0),
    path text NOT NULL,
    source text NOT NULL DEFAULT '',
    folder boolean NOT NULL,
    parent_idx integer NOT NULL,
    note_id uuid,
    converted boolean NOT NULL DEFAULT false,
    warnings jsonb NOT NULL DEFAULT '[]'::jsonb,
    PRIMARY KEY (import_id, idx)
);
CREATE INDEX mindmax_import_items_note ON public.mindmax_import_items(note_id) WHERE note_id IS NOT NULL;
