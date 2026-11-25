-- Task items may now carry an optional owner and due date (note schema version 3).
-- Versions 1 and 2 stay valid for notes that do not use them; old clients refuse version 3.
ALTER TABLE public.mindmax_notes DROP CONSTRAINT mindmax_notes_schema_version_check;
ALTER TABLE public.mindmax_notes ADD CONSTRAINT mindmax_notes_schema_version_check CHECK (schema_version IN (1, 2, 3));
