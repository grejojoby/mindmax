-- Permanent deletion (R1.1, decision 0004 section 4). A trashed note can be deleted forever with its versions, files,
-- meetings and shares. A small registry row keeps only the note ID, its final revision and the request's receipt, so
-- an exact retry replays and a device asking about the note learns it was purged. Deleting a note row records a
-- purge marker in the change feed as a 'trash' event with purged=true (older clients already drop clean copies on a
-- newer trash event). Purge markers expire after 90 days together with a per-workspace floor cursor; a device behind
-- the floor resynchronizes. Adding columns with constant defaults does not rewrite the feed table.
CREATE TABLE public.mindmax_purged_notes (
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    note_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    mutation_id uuid NOT NULL,
    payload_hash bytea NOT NULL CHECK (octet_length(payload_hash) = 32),
    freed_bytes bigint NOT NULL CHECK (freed_bytes >= 0),
    purged_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (owner_id, workspace_id, note_id)
);

-- Empty trash runs in bounded batches; each batch request keeps its result for exact replay for a day.
CREATE TABLE public.mindmax_trash_empty_receipts (
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    mutation_id uuid NOT NULL,
    payload_hash bytea NOT NULL CHECK (octet_length(payload_hash) = 32),
    deleted integer NOT NULL CHECK (deleted >= 0),
    freed_bytes bigint NOT NULL CHECK (freed_bytes >= 0),
    remaining boolean NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (owner_id, workspace_id, mutation_id)
);

ALTER TABLE public.mindmax_sync_changes
    ADD COLUMN purged boolean NOT NULL DEFAULT false,
    ADD COLUMN recorded_at timestamptz;
CREATE INDEX mindmax_sync_changes_purged ON public.mindmax_sync_changes(recorded_at) WHERE purged;
ALTER TABLE public.mindmax_sync_counters
    ADD COLUMN floor_cursor bigint NOT NULL DEFAULT 0 CHECK (floor_cursor >= 0);

CREATE FUNCTION public.mindmax_record_note_purge() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE next_cursor bigint;
BEGIN
    INSERT INTO public.mindmax_sync_counters AS counter(owner_id,workspace_id,current_cursor)
      VALUES(OLD.owner_id,OLD.workspace_id,1)
      ON CONFLICT(owner_id,workspace_id) DO UPDATE SET current_cursor=counter.current_cursor+1
      RETURNING current_cursor INTO next_cursor;
    INSERT INTO public.mindmax_sync_changes(owner_id,workspace_id,cursor,note_id,kind,revision,purged,recorded_at)
      VALUES(OLD.owner_id,OLD.workspace_id,next_cursor,OLD.id,'trash',OLD.revision+1,true,clock_timestamp());
    RETURN OLD;
END $$;
CREATE TRIGGER mindmax_note_purges AFTER DELETE ON public.mindmax_notes
    FOR EACH ROW EXECUTE FUNCTION public.mindmax_record_note_purge();
