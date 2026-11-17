-- The counter row is locked until commit, making each scope's cursors commit ordered.
CREATE TABLE public.mindmax_sync_counters (
    owner_id text NOT NULL, workspace_id text NOT NULL,
    current_cursor bigint NOT NULL CHECK (current_cursor >= 0),
    PRIMARY KEY(owner_id, workspace_id)
);
CREATE TABLE public.mindmax_sync_changes (
    owner_id text NOT NULL, workspace_id text NOT NULL,
    cursor bigint NOT NULL CHECK (cursor > 0), note_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('upsert', 'trash')),
    revision bigint NOT NULL CHECK (revision > 0),
    PRIMARY KEY(owner_id, workspace_id, cursor)
);
CREATE FUNCTION public.mindmax_record_note_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE next_cursor bigint;
BEGIN
    -- Do not emit view timestamps or an idempotent update.
    IF TG_OP = 'UPDATE' AND ROW(OLD.title, OLD.schema_version, OLD.content, OLD.revision, OLD.parent_id, OLD.favorite, OLD.deleted_at)
        IS NOT DISTINCT FROM ROW(NEW.title, NEW.schema_version, NEW.content, NEW.revision, NEW.parent_id, NEW.favorite, NEW.deleted_at) THEN
        RETURN NEW;
    END IF;
    INSERT INTO public.mindmax_sync_counters AS counter(owner_id,workspace_id,current_cursor)
      VALUES(NEW.owner_id,NEW.workspace_id,1)
      ON CONFLICT(owner_id,workspace_id) DO UPDATE SET current_cursor=counter.current_cursor+1
      RETURNING current_cursor INTO next_cursor;
    INSERT INTO public.mindmax_sync_changes(owner_id,workspace_id,cursor,note_id,kind,revision)
      VALUES(NEW.owner_id,NEW.workspace_id,next_cursor,NEW.id,CASE WHEN NEW.deleted_at IS NULL THEN 'upsert' ELSE 'trash' END,NEW.revision);
    RETURN NEW;
END $$;
CREATE TRIGGER mindmax_note_changes AFTER INSERT OR UPDATE ON public.mindmax_notes
    FOR EACH ROW EXECUTE FUNCTION public.mindmax_record_note_change();
