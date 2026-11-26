-- Speech provider choice (P4.3). FastRouter returns text only; Sarvam's batch API returns speaker turns with times.
-- The Sarvam key is encrypted by the application like the FastRouter key, and is separate from it.
ALTER TABLE public.mindmax_meeting_settings
    ADD COLUMN speech_provider text NOT NULL DEFAULT 'fastrouter' CHECK (speech_provider IN ('fastrouter', 'sarvam')),
    ADD COLUMN sarvam_key_ciphertext bytea,
    ADD COLUMN sarvam_model text NOT NULL DEFAULT 'saaras:v4' CHECK (char_length(sarvam_model) BETWEEN 1 AND 60),
    ADD COLUMN sarvam_mode text NOT NULL DEFAULT 'transcribe' CHECK (sarvam_mode IN ('transcribe', 'codemix', 'translit', 'verbatim'));
