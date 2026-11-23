-- Meetings: provider settings (key encrypted by the application), recorded audio
-- chunks, durable processing jobs, and the stored transcript and minutes.
CREATE TABLE public.mindmax_meeting_settings (
    workspace_id text PRIMARY KEY REFERENCES public.mindmax_workspaces(id),
    base_url text NOT NULL CHECK (char_length(base_url) BETWEEN 1 AND 300),
    api_key_ciphertext bytea,
    transcription_model text NOT NULL CHECK (char_length(transcription_model) BETWEEN 1 AND 100),
    summary_model text NOT NULL DEFAULT '' CHECK (char_length(summary_model) <= 100),
    language text NOT NULL DEFAULT 'auto' CHECK (language ~ '^(auto|[a-z]{2})$'),
    consent_audio boolean NOT NULL DEFAULT false,
    consent_text boolean NOT NULL DEFAULT false,
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE public.mindmax_meetings (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 300),
    source text NOT NULL CHECK (source IN ('recording','upload')),
    parts jsonb,
    audio_bytes bigint NOT NULL DEFAULT 0 CHECK (audio_bytes >= 0),
    duration_seconds double precision,
    transcript jsonb,
    minutes jsonb,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
CREATE INDEX mindmax_meetings_list ON public.mindmax_meetings(owner_id, workspace_id, created_at DESC, id);
CREATE TABLE public.mindmax_meeting_chunks (
    meeting_id uuid NOT NULL REFERENCES public.mindmax_meetings(id) ON DELETE CASCADE,
    part integer NOT NULL CHECK (part BETWEEN 0 AND 49),
    idx integer NOT NULL CHECK (idx BETWEEN 0 AND 19999),
    size bigint NOT NULL CHECK (size BETWEEN 1 AND 8388608),
    sha256 bytea NOT NULL CHECK (octet_length(sha256) = 32),
    PRIMARY KEY (meeting_id, part, idx)
);
CREATE TABLE public.mindmax_meeting_jobs (
    id uuid PRIMARY KEY,
    meeting_id uuid NOT NULL REFERENCES public.mindmax_meetings(id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('transcribe','minutes')),
    language text NOT NULL DEFAULT 'en' CHECK (language IN ('en','hi','hinglish')),
    state text NOT NULL CHECK (state IN ('queued','running','done','failed')),
    attempts integer NOT NULL DEFAULT 0,
    lease_until timestamptz,
    error_code text,
    error_message text,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX mindmax_meeting_jobs_active ON public.mindmax_meeting_jobs(meeting_id) WHERE state IN ('queued','running');
CREATE INDEX mindmax_meeting_jobs_latest ON public.mindmax_meeting_jobs(meeting_id, created_at DESC);
CREATE INDEX mindmax_meeting_jobs_claim ON public.mindmax_meeting_jobs(created_at) WHERE state IN ('queued','running');
