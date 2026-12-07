-- Note templates (D4, storyboard approved 7 December 2026): the member's Templates note is marked on the note itself,
-- so the server can leave its subtree out of Tasks and Decisions. Personal metadata like the icon and favorite: setting
-- it never changes the note's revision, content or latest receipt. At most one note per member is marked (it moves when
-- another is chosen), and a marked note stays at the top level.
ALTER TABLE public.mindmax_notes
    ADD COLUMN is_templates boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT mindmax_notes_templates_top_level CHECK (NOT is_templates OR parent_id IS NULL);
CREATE UNIQUE INDEX mindmax_notes_one_templates ON public.mindmax_notes(owner_id, workspace_id) WHERE is_templates;
