-- Meaning search on pgvector half-precision vectors (P3.4, docs/decisions/0006-pgvector-halfvec.md). Exact scoring
-- over plain real[] took a p95 of 3.2 s at 100,000 notes; pgvector scores in compiled code and halves vector storage.
-- Retrieval stays exact (no approximate index). The extension must already exist or the role must be allowed to
-- create it; otherwise this migration fails and nothing changes. A database admin creates it once with:
--   CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;

ALTER TABLE public.mindmax_note_chunks DROP CONSTRAINT mindmax_note_chunks_embedding_check;
ALTER TABLE public.mindmax_note_chunks ALTER COLUMN embedding TYPE public.halfvec USING embedding::public.halfvec;
ALTER TABLE public.mindmax_note_chunks ADD CONSTRAINT mindmax_note_chunks_embedding_check
    CHECK (public.vector_dims(embedding) BETWEEN 1 AND 8192);
