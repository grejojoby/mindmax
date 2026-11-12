CREATE TABLE public.mindmax_installation (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    setup_key_hash bytea,
    setup_key_expires_at timestamptz,
    configured boolean NOT NULL DEFAULT false
);
INSERT INTO public.mindmax_installation (singleton) VALUES (true);
CREATE TABLE public.mindmax_users (
    id text PRIMARY KEY,
    name text NOT NULL,
    email text NOT NULL UNIQUE,
    password_salt bytea NOT NULL,
    password_hash bytea NOT NULL,
    password_iterations integer NOT NULL DEFAULT 600000 CHECK (password_iterations BETWEEN 600000 AND 10000000),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE public.mindmax_workspaces (
    id text PRIMARY KEY,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE public.mindmax_memberships (
    user_id text NOT NULL REFERENCES public.mindmax_users(id),
    workspace_id text NOT NULL REFERENCES public.mindmax_workspaces(id),
    role text NOT NULL CHECK (role IN ('owner')),
    PRIMARY KEY (user_id, workspace_id)
);
CREATE TABLE public.mindmax_sessions (
    token_hash bytea PRIMARY KEY,
    user_id text NOT NULL,
    workspace_id text NOT NULL,
    expires_at timestamptz NOT NULL,
    FOREIGN KEY (user_id, workspace_id) REFERENCES public.mindmax_memberships(user_id, workspace_id)
);
CREATE INDEX mindmax_sessions_expiry ON public.mindmax_sessions(expires_at);
-- Fixed global buckets keep brute-force state bounded across processes and restarts.
CREATE TABLE public.mindmax_auth_limits (
    action text PRIMARY KEY CHECK (action IN ('setup', 'login')),
    window_start timestamptz NOT NULL,
    attempts integer NOT NULL
);
