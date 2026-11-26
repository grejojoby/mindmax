-- Imports may now be Notion exports (Markdown & CSV), converted through the Markdown pipeline.
ALTER TABLE public.mindmax_imports DROP CONSTRAINT mindmax_imports_kind_check;
ALTER TABLE public.mindmax_imports ADD CONSTRAINT mindmax_imports_kind_check CHECK (kind IN ('markdown', 'native', 'notion'));
