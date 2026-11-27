-- Imports into a project (P7.6): the project an import's top-level notes go into, and whether the import created it
-- (so undoing the import can remove a project it made, once that project holds no notes).
ALTER TABLE public.mindmax_imports
    ADD COLUMN project_id uuid REFERENCES public.mindmax_projects(id) ON DELETE SET NULL,
    ADD COLUMN created_project boolean NOT NULL DEFAULT false;
