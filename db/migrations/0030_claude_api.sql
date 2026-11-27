-- The Claude API as the text provider (P5.5): minutes, Ask AI and agents can use an Anthropic Console API key instead of
-- the OpenAI-compatible router. Transcription and embeddings stay on the router or Sarvam.
ALTER TABLE public.mindmax_meeting_settings
    ADD COLUMN text_provider text NOT NULL DEFAULT 'router' CHECK (text_provider IN ('router', 'anthropic')),
    ADD COLUMN anthropic_key_ciphertext bytea,
    ADD COLUMN anthropic_model text NOT NULL DEFAULT 'claude-sonnet-5-5' CHECK (char_length(anthropic_model) BETWEEN 1 AND 100);
