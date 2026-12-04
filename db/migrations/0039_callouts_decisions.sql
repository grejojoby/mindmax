-- Callout and decision blocks (note schema version 5). Older clients refuse version 5 notes instead of dropping the blocks.
ALTER TABLE public.mindmax_notes DROP CONSTRAINT mindmax_notes_schema_version_check;
ALTER TABLE public.mindmax_notes ADD CONSTRAINT mindmax_notes_schema_version_check CHECK (schema_version IN (1, 2, 3, 4, 5));
