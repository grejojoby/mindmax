-- Searching inside files (L5 stage 1). Text is extracted on this server, never by an AI provider: plain-text files
-- directly, PDFs with pdftotext and images with tesseract when those tools are installed. One row per attachment
-- records the outcome; deleting the attachment deletes its text. The search vector combines 'simple' and 'english'
-- like notes (migration 0018).
CREATE TABLE public.mindmax_attachment_text (
    attachment_id uuid PRIMARY KEY REFERENCES public.mindmax_attachments(id) ON DELETE CASCADE,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    status text NOT NULL CHECK (status IN ('indexed', 'empty', 'unsupported', 'no_tool', 'failed', 'over_budget')),
    extractor text NOT NULL DEFAULT '' CHECK (char_length(extractor) <= 40),
    chars integer NOT NULL DEFAULT 0 CHECK (chars BETWEEN 0 AND 1000000),
    body text NOT NULL DEFAULT '' CHECK (char_length(body) <= 1000000),
    extracted_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    search_vector tsvector GENERATED ALWAYS AS (
        to_tsvector('simple'::regconfig, body) || to_tsvector('english'::regconfig, body)
    ) STORED
);
CREATE INDEX mindmax_attachment_text_search ON public.mindmax_attachment_text USING gin (search_vector) WHERE status = 'indexed';
CREATE INDEX mindmax_attachment_text_scope ON public.mindmax_attachment_text(owner_id, workspace_id);
