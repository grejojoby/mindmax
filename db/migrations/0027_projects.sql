-- Personal projects (P7.1). A project groups notes (and so their meetings). Every note carries the project of its
-- top-level ancestor (NULL: no project); the application keeps sub-notes in their parent's project on create and move.
-- Deleting a project first moves or trashes its notes; the FK only guards against dangling references.
CREATE TABLE public.mindmax_projects (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
CREATE INDEX mindmax_projects_list ON public.mindmax_projects(owner_id, workspace_id, created_at);

ALTER TABLE public.mindmax_notes ADD COLUMN project_id uuid REFERENCES public.mindmax_projects(id) ON DELETE SET NULL;
CREATE INDEX mindmax_notes_project_roots ON public.mindmax_notes(owner_id, workspace_id, project_id) WHERE parent_id IS NULL AND deleted_at IS NULL;
