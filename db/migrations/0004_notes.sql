CREATE TABLE public.mindmax_notes (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL REFERENCES public.mindmax_users(id),
    workspace_id text NOT NULL REFERENCES public.mindmax_workspaces(id),
    title text NOT NULL CHECK (char_length(title) <= 300),
    schema_version integer NOT NULL CHECK (schema_version = 1),
    content jsonb NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    latest_mutation_id uuid NOT NULL,
    latest_payload_hash bytea NOT NULL CHECK (octet_length(latest_payload_hash) = 32)
);
CREATE INDEX mindmax_notes_owner_page ON public.mindmax_notes(owner_id, workspace_id, id);
