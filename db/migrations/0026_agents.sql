-- Agents (P5.1, P5.2, P5.7; decision 0007). A run is a bounded loop between the summary model and fixed tools; its
-- write tools only build a proposal, which a person reviews and applies. Agents have their own permission, off by
-- default. Runs keep tool names, note IDs and counts, never note text.
ALTER TABLE public.mindmax_meeting_settings ADD COLUMN consent_agents boolean NOT NULL DEFAULT false;

CREATE TABLE public.mindmax_agent_proposals (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    request text NOT NULL CHECK (char_length(request) BETWEEN 1 AND 2000),
    summary text NOT NULL DEFAULT '' CHECK (char_length(summary) <= 4000),
    operations jsonb NOT NULL,
    state text NOT NULL CHECK (state IN ('pending', 'applied', 'undone', 'discarded')),
    undo jsonb,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at timestamptz NOT NULL,
    applied_at timestamptz,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
CREATE INDEX mindmax_agent_proposals_list ON public.mindmax_agent_proposals(owner_id, workspace_id, created_at DESC);

CREATE TABLE public.mindmax_agent_runs (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    request text NOT NULL CHECK (char_length(request) BETWEEN 1 AND 2000),
    context_note_id uuid,
    state text NOT NULL CHECK (state IN ('running', 'done', 'failed', 'cancelled')),
    steps jsonb NOT NULL DEFAULT '[]',
    model_calls integer NOT NULL DEFAULT 0,
    tool_calls integer NOT NULL DEFAULT 0,
    error_code text,
    error_message text CHECK (char_length(error_message) <= 300),
    proposal_id uuid REFERENCES public.mindmax_agent_proposals(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at timestamptz,
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
-- One running run per person.
CREATE UNIQUE INDEX mindmax_agent_runs_one_running ON public.mindmax_agent_runs(owner_id, workspace_id) WHERE state = 'running';
CREATE INDEX mindmax_agent_runs_list ON public.mindmax_agent_runs(owner_id, workspace_id, created_at DESC);
