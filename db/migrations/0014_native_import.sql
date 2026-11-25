-- Imports may now restore a Mindmax complete archive (export format mindmax-native) as well as Markdown.
ALTER TABLE public.mindmax_imports DROP CONSTRAINT mindmax_imports_kind_check;
ALTER TABLE public.mindmax_imports ADD CONSTRAINT mindmax_imports_kind_check CHECK (kind IN ('markdown', 'native'));
