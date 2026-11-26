-- One-way export of a workspace's notes to a Git repository the person connects (P2.8).
-- The access token is sealed with the installation key (MINDMAX_SECRET_KEY) and never returned.
CREATE TABLE public.mindmax_git_sync (
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    repo_url text NOT NULL CHECK (char_length(repo_url) BETWEEN 1 AND 500),
    branch text NOT NULL CHECK (char_length(branch) BETWEEN 1 AND 100),
    directory text NOT NULL CHECK (char_length(directory) BETWEEN 1 AND 100),
    username text NOT NULL DEFAULT '' CHECK (char_length(username) <= 100),
    token_sealed bytea,
    interval_minutes integer NOT NULL DEFAULT 60 CHECK (interval_minutes = 0 OR interval_minutes BETWEEN 15 AND 10080),
    paused boolean NOT NULL DEFAULT false,
    last_run_at timestamptz,
    last_success_at timestamptz,
    last_error text NOT NULL DEFAULT '' CHECK (char_length(last_error) <= 1000),
    last_commit text NOT NULL DEFAULT '' CHECK (last_commit = '' OR last_commit ~ '^[0-9a-f]{40,64}$'),
    last_report jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (owner_id, workspace_id),
    FOREIGN KEY (owner_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
