-- Ask AI (P3.5) sends the selected notes' text and the question to the summary (chat) model. That is new data
-- leaving the server, so it has its own permission, off by default, separate from sending transcripts for minutes.
ALTER TABLE public.mindmax_meeting_settings ADD COLUMN consent_ask boolean NOT NULL DEFAULT false;
