-- Edit shares (L3 stage 1, decision 0010): a person share may allow editing the shared notes' title and content.
-- Links stay read-only. A note remembers who saved it last when that was not its owner.
ALTER TABLE public.mindmax_shares
    ADD COLUMN can_edit boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT mindmax_shares_edit_person CHECK (NOT can_edit OR recipient_id IS NOT NULL);
ALTER TABLE public.mindmax_notes ADD COLUMN edited_by text;

-- Every new revision records its editor from the transaction setting mindmax.editor, which only a shared editor's
-- save sets; any other save (the owner, agents, imports, restores) clears it.
CREATE FUNCTION public.mindmax_note_editor() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.revision IS DISTINCT FROM OLD.revision THEN
        NEW.edited_by := NULLIF(pg_catalog.current_setting('mindmax.editor', true), '');
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER mindmax_note_editor BEFORE UPDATE ON public.mindmax_notes
    FOR EACH ROW EXECUTE FUNCTION public.mindmax_note_editor();
