-- Nested projects (30 November 2026, docs/design/nested-projects-storyboard.md). A project may sit under another
-- project of the same owner and workspace; the application refuses cycles and limits depth to 6. Shares and
-- project-scoped search cover a project's whole branch, through the two functions below.
ALTER TABLE public.mindmax_projects ADD COLUMN parent_id uuid REFERENCES public.mindmax_projects(id) ON DELETE RESTRICT;
ALTER TABLE public.mindmax_projects ADD CONSTRAINT mindmax_projects_not_own_parent CHECK (parent_id IS NULL OR parent_id <> id);
CREATE INDEX mindmax_projects_children ON public.mindmax_projects(parent_id) WHERE parent_id IS NOT NULL;

-- The project and every project under it.
CREATE FUNCTION public.mindmax_project_branch(root uuid) RETURNS SETOF uuid LANGUAGE sql STABLE PARALLEL SAFE AS $$
    WITH RECURSIVE branch(id, depth) AS (
        SELECT root, 0
        UNION ALL SELECT p.id, b.depth + 1 FROM public.mindmax_projects p JOIN branch b ON p.parent_id = b.id WHERE b.depth < 16
    ) SELECT id FROM branch
$$;

-- The project and every project above it.
CREATE FUNCTION public.mindmax_project_lineage(leaf uuid) RETURNS SETOF uuid LANGUAGE sql STABLE PARALLEL SAFE AS $$
    WITH RECURSIVE lineage(id, depth) AS (
        SELECT leaf, 0
        UNION ALL SELECT p.parent_id, l.depth + 1 FROM public.mindmax_projects p JOIN lineage l ON p.id = l.id WHERE p.parent_id IS NOT NULL AND l.depth < 16
    ) SELECT id FROM lineage
$$;
