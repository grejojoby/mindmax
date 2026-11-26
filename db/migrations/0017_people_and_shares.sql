-- People and read-only sharing (P2.4). The installation's first account (from setup) is its administrator
-- and may add people; each person owns one personal workspace. A note may be shared read-only with a
-- named account or through a secret link, with or without its sub-notes.
ALTER TABLE public.mindmax_users
    ADD COLUMN admin boolean NOT NULL DEFAULT false,
    ADD COLUMN must_change_password boolean NOT NULL DEFAULT false,
    ADD COLUMN disabled_at timestamptz;
UPDATE public.mindmax_users SET admin=true WHERE id=(SELECT id FROM public.mindmax_users ORDER BY created_at, id LIMIT 1);

CREATE TABLE public.mindmax_shares (
    id uuid PRIMARY KEY,
    owner_id text NOT NULL,
    workspace_id text NOT NULL,
    note_id uuid NOT NULL,
    recipient_id text REFERENCES public.mindmax_users(id),
    link_hash bytea UNIQUE CHECK (link_hash IS NULL OR octet_length(link_hash) = 32),
    include_children boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at timestamptz,
    CHECK ((recipient_id IS NULL) <> (link_hash IS NULL)),
    CHECK (recipient_id IS NULL OR recipient_id <> owner_id),
    FOREIGN KEY (owner_id, workspace_id, note_id) REFERENCES public.mindmax_notes(owner_id, workspace_id, id)
);
CREATE INDEX mindmax_shares_note ON public.mindmax_shares(owner_id, workspace_id, note_id) WHERE revoked_at IS NULL;
CREATE INDEX mindmax_shares_recipient ON public.mindmax_shares(recipient_id) WHERE revoked_at IS NULL;
-- One live share per note and person; a link share may be made again after revoking.
CREATE UNIQUE INDEX mindmax_shares_one_per_person ON public.mindmax_shares(note_id, recipient_id) WHERE revoked_at IS NULL AND recipient_id IS NOT NULL;
