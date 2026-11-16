CREATE TABLE public.mindmax_attachments (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    note_id uuid NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 180),
    media_type text NOT NULL,
    size bigint NOT NULL CHECK (size BETWEEN 1 AND 26214400),
    storage_key text NOT NULL UNIQUE CHECK (storage_key ~ '^blob-[0-9a-f]{64}$'),
    content_hash bytea NOT NULL CHECK (octet_length(content_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (owner_id,workspace_id,note_id)
        REFERENCES public.mindmax_notes(owner_id,workspace_id,id)
);
CREATE INDEX mindmax_attachments_note ON public.mindmax_attachments(owner_id,workspace_id,note_id,id);
