-- Keyword search over notes (P3.2). The searchable text of a note is its title plus every text node of its
-- document. Two configurations are combined: 'simple' keeps every word as written (Hindi in Devanagari,
-- Romanised Hinglish, names, codes) and 'english' adds stemmed forms (meetings -> meet). Titles weigh more.
-- The column is generated, so it always matches the current content; history and trash are not indexed
-- separately and trashed notes are excluded at query time. Adding it rewrites the notes table once.
CREATE FUNCTION public.mindmax_note_text(doc jsonb) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT left(coalesce(string_agg(v #>> '{}', ' '), ''), 250000)
    FROM jsonb_path_query(doc, 'strict $.**.text') AS v
$$;

ALTER TABLE public.mindmax_notes ADD COLUMN search_vector tsvector GENERATED ALWAYS AS (
    setweight(to_tsvector('simple'::regconfig, title), 'A') ||
    setweight(to_tsvector('english'::regconfig, title), 'A') ||
    setweight(to_tsvector('simple'::regconfig, public.mindmax_note_text(content)), 'B') ||
    setweight(to_tsvector('english'::regconfig, public.mindmax_note_text(content)), 'B')
) STORED;

CREATE INDEX mindmax_notes_search ON public.mindmax_notes USING gin (search_vector) WHERE deleted_at IS NULL;
