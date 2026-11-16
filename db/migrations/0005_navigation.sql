ALTER TABLE public.mindmax_notes
    ADD COLUMN parent_id uuid,
    ADD COLUMN favorite boolean NOT NULL DEFAULT false,
    ADD COLUMN last_viewed_at timestamptz,
    ADD CONSTRAINT mindmax_notes_owner_identity UNIQUE (owner_id, workspace_id, id),
    ADD CONSTRAINT mindmax_notes_parent_owner FOREIGN KEY (owner_id, workspace_id, parent_id)
        REFERENCES public.mindmax_notes(owner_id, workspace_id, id),
    ADD CONSTRAINT mindmax_notes_not_self_parent CHECK (parent_id IS NULL OR parent_id <> id);
CREATE INDEX mindmax_notes_children ON public.mindmax_notes(owner_id, workspace_id, parent_id, id);
CREATE INDEX mindmax_notes_favorites ON public.mindmax_notes(owner_id, workspace_id, id) WHERE favorite;
CREATE INDEX mindmax_notes_recent ON public.mindmax_notes(owner_id, workspace_id, last_viewed_at DESC, id) WHERE last_viewed_at IS NOT NULL;
