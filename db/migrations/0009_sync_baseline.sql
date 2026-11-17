-- Backfill notes that predate the change feed, so older cached copies can
-- discover edits made before migration 0008. This lock prevents a writer from
-- changing a note between identifying the baseline and recording its event.
-- On large instances, allow time and temporary disk for the distinct scan;
-- this is a one-time migration and retains no duplicate-content snapshots.
LOCK TABLE public.mindmax_notes IN SHARE ROW EXCLUSIVE MODE;

CREATE TEMPORARY TABLE mindmax_existing_sync_note_ids ON COMMIT DROP AS
    SELECT DISTINCT owner_id, workspace_id, note_id FROM public.mindmax_sync_changes;
CREATE UNIQUE INDEX ON mindmax_existing_sync_note_ids(owner_id, workspace_id, note_id);

WITH missing AS MATERIALIZED (
    SELECT n.owner_id, n.workspace_id, n.id, n.revision, n.deleted_at,
           row_number() OVER (PARTITION BY n.owner_id,n.workspace_id ORDER BY n.id) AS position
    FROM public.mindmax_notes n
    WHERE NOT EXISTS (
        SELECT 1 FROM mindmax_existing_sync_note_ids e
        WHERE e.owner_id=n.owner_id AND e.workspace_id=n.workspace_id AND e.note_id=n.id
    )
), totals AS (
    SELECT owner_id,workspace_id,count(*) AS total FROM missing GROUP BY owner_id,workspace_id
), advanced AS (
    INSERT INTO public.mindmax_sync_counters AS counter(owner_id,workspace_id,current_cursor)
        SELECT owner_id,workspace_id,total FROM totals
    ON CONFLICT(owner_id,workspace_id) DO UPDATE
        SET current_cursor=counter.current_cursor+EXCLUDED.current_cursor
    RETURNING owner_id,workspace_id,current_cursor
)
INSERT INTO public.mindmax_sync_changes(owner_id,workspace_id,cursor,note_id,kind,revision)
SELECT m.owner_id,m.workspace_id,a.current_cursor-t.total+m.position,m.id,
       CASE WHEN m.deleted_at IS NULL THEN 'upsert' ELSE 'trash' END,m.revision
FROM missing m
JOIN totals t USING(owner_id,workspace_id)
JOIN advanced a USING(owner_id,workspace_id);
