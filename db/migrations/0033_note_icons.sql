-- UI refresh 7 (27 November 2026): an optional icon per note, personal metadata like favorite.
-- Setting it never changes the note's revision, content or latest receipt.
ALTER TABLE public.mindmax_notes
    ADD COLUMN icon text,
    ADD CONSTRAINT mindmax_notes_icon_size CHECK (icon IS NULL OR (octet_length(icon) BETWEEN 1 AND 64 AND char_length(icon) <= 16));
