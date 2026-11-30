-- The owner's order of projects in the sidebar (review, 30 November 2026). NULL means never placed: such projects
-- follow the placed ones, by name, as before.
ALTER TABLE public.mindmax_projects ADD COLUMN position integer CHECK (position IS NULL OR position >= 0);
