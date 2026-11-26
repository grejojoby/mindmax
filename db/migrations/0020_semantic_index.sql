-- Semantic index of notes (P3.3). Each live note is cut into deterministic chunks; each chunk stores its text hash,
-- the embedding model and the vector, so unchanged chunks are never embedded again and a model change is visible.
-- Vectors are plain real[] for now (exact search, no extension privilege needed); pgvector is a P3.4 decision.
CREATE TABLE public.mindmax_note_chunks (
    note_id uuid NOT NULL,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    chunk_index integer NOT NULL CHECK (chunk_index >= 0),
    content_hash bytea NOT NULL CHECK (octet_length(content_hash) = 32),
    text text NOT NULL,
    model text NOT NULL CHECK (char_length(model) BETWEEN 1 AND 100),
    embedding real[] NOT NULL CHECK (cardinality(embedding) BETWEEN 1 AND 8192),
    note_revision bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (note_id, chunk_index),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES public.mindmax_notes(owner_id, workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX mindmax_note_chunks_scope ON public.mindmax_note_chunks(owner_id, workspace_id, model);

-- The outbox: a note change enqueues the note in the same transaction as the change itself.
CREATE TABLE public.mindmax_embedding_queue (
    note_id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    enqueued_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    not_before timestamptz NOT NULL DEFAULT clock_timestamp(),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error text NOT NULL DEFAULT '' CHECK (char_length(last_error) <= 300)
);
CREATE INDEX mindmax_embedding_queue_due ON public.mindmax_embedding_queue(not_before, enqueued_at);

CREATE FUNCTION public.mindmax_enqueue_embedding() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' OR NEW.content IS DISTINCT FROM OLD.content OR NEW.title IS DISTINCT FROM OLD.title
       OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at THEN
        INSERT INTO public.mindmax_embedding_queue(note_id, owner_id, workspace_id) VALUES (NEW.id, NEW.owner_id, NEW.workspace_id)
        ON CONFLICT (note_id) DO UPDATE SET enqueued_at = clock_timestamp(), not_before = clock_timestamp(), attempts = 0, last_error = '';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER mindmax_notes_enqueue_embedding AFTER INSERT OR UPDATE ON public.mindmax_notes
    FOR EACH ROW EXECUTE FUNCTION public.mindmax_enqueue_embedding();

-- Existing notes are queued once; nothing is sent until embeddings are allowed and a model is set.
INSERT INTO public.mindmax_embedding_queue(note_id, owner_id, workspace_id)
SELECT id, owner_id, workspace_id FROM public.mindmax_notes WHERE deleted_at IS NULL ON CONFLICT DO NOTHING;
