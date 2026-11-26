-- Provider capability, privacy and budget settings (P3.1). Embeddings get their own model and consent, separate
-- from audio and transcript text. Optional monthly budgets cap what may be sent; NULL means no limit. Usage is
-- reserved before anything is sent, per workspace, calendar month (UTC) and capability.
ALTER TABLE public.mindmax_meeting_settings
    ADD COLUMN embedding_model text NOT NULL DEFAULT '' CHECK (char_length(embedding_model) <= 100),
    ADD COLUMN consent_embeddings boolean NOT NULL DEFAULT false,
    ADD COLUMN budget_audio_minutes integer CHECK (budget_audio_minutes IS NULL OR budget_audio_minutes BETWEEN 0 AND 1000000),
    ADD COLUMN budget_text_requests integer CHECK (budget_text_requests IS NULL OR budget_text_requests BETWEEN 0 AND 1000000),
    ADD COLUMN budget_embedding_chars bigint CHECK (budget_embedding_chars IS NULL OR budget_embedding_chars BETWEEN 0 AND 1000000000000);

CREATE TABLE public.mindmax_ai_usage (
    workspace_id text NOT NULL REFERENCES public.mindmax_workspaces(id),
    month date NOT NULL,
    capability text NOT NULL CHECK (capability IN ('audio', 'text', 'embedding')),
    units bigint NOT NULL DEFAULT 0 CHECK (units >= 0),
    requests integer NOT NULL DEFAULT 0 CHECK (requests >= 0),
    PRIMARY KEY (workspace_id, month, capability)
);
