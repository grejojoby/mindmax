-- Read-only project grants (P7.4): a named person may read every live note in one of the owner's projects, with
-- sub-notes and files, including notes added later. Deleting the project ends its grants; revoking sets revoked_at.
CREATE TABLE public.mindmax_project_shares (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    project_id uuid NOT NULL REFERENCES public.mindmax_projects(id) ON DELETE CASCADE,
    recipient_id text NOT NULL REFERENCES public.mindmax_users(id),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at timestamptz,
    CHECK (recipient_id <> owner_id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
CREATE INDEX mindmax_project_shares_recipient ON public.mindmax_project_shares(recipient_id) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX mindmax_project_shares_one_per_person ON public.mindmax_project_shares(project_id, recipient_id) WHERE revoked_at IS NULL;
CREATE INDEX mindmax_notes_project ON public.mindmax_notes(project_id) WHERE deleted_at IS NULL AND project_id IS NOT NULL;
