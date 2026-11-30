-- Toggle blocks (note schema version 4): a block whose first paragraph is its title and whose other blocks fold away.
-- Meeting minutes put the raw transcript in one. Older clients refuse version 4 notes instead of dropping the block.
ALTER TABLE public.mindmax_notes DROP CONSTRAINT mindmax_notes_schema_version_check;
ALTER TABLE public.mindmax_notes ADD CONSTRAINT mindmax_notes_schema_version_check CHECK (schema_version IN (1, 2, 3, 4));
