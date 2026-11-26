-- Transcript corrections (P4.4). The transcript is revisioned; the provider's original is kept from the first edit so
-- it can be restored; minutes record the transcript revision they were written from, so a later correction shows them
-- as out of date. Segment IDs and times never change, so evidence links stay valid.
ALTER TABLE public.mindmax_meetings
    ADD COLUMN transcript_revision integer NOT NULL DEFAULT 0 CHECK (transcript_revision >= 0),
    ADD COLUMN transcript_original jsonb,
    ADD COLUMN minutes_transcript_revision integer;
UPDATE public.mindmax_meetings SET minutes_transcript_revision = 0 WHERE minutes IS NOT NULL;
