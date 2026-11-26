-- Meeting audio retention and deletion (P4.8). Source audio is kept for a workspace-wide number of days after a
-- transcript is made (default 30; NULL keeps it until deleted; 0 deletes it once the transcript is ready). A meeting
-- can be marked to keep its audio. Transcripts and minutes are kept until the meeting is deleted. Existing transcribed
-- meetings start their clock now, so an upgrade never deletes audio at once.
ALTER TABLE public.mindmax_meeting_settings
    ADD COLUMN audio_retention_days integer DEFAULT 30 CHECK (audio_retention_days IS NULL OR audio_retention_days BETWEEN 0 AND 3650);

ALTER TABLE public.mindmax_meetings
    ADD COLUMN transcribed_at timestamptz,
    ADD COLUMN keep_audio boolean NOT NULL DEFAULT false,
    ADD COLUMN audio_deleted_at timestamptz;
UPDATE public.mindmax_meetings SET transcribed_at = CURRENT_TIMESTAMP WHERE transcript IS NOT NULL;
CREATE INDEX mindmax_meetings_audio_expiry ON public.mindmax_meetings(transcribed_at)
    WHERE audio_deleted_at IS NULL AND transcribed_at IS NOT NULL AND NOT keep_audio;
