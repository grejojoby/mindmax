-- D3: what was generated into a meeting's minutes note, so regeneration can tell "only task state changed"
-- (checked, owner, due) from a real edit. sha256 of the note title and content with block ids and task-item state
-- normalised away. NULL for meetings written before this migration: they keep the revision rule.
ALTER TABLE public.mindmax_meetings ADD COLUMN minutes_note_fingerprint bytea;
