-- RexiO Niuna — persist GitHub App repository selection.
--
-- GitHub documents that installation_repositories.repositories_removed
-- is empty when repository_selection changes from "all" to "selected".
-- The backend therefore records the last known selection so it can
-- detect that transition (including legacy installations whose stored
-- selection is still null/unknown) and reconcile the complete selected
-- set through the GitHub API instead of leaving stale all-repositories
-- rows active.

set search_path = public, extensions;

alter table public.installations
  add column repository_selection text
    check (repository_selection in ('all', 'selected'));

comment on column public.installations.repository_selection is
  'Last known GitHub App repository selection: all or selected. Null means unknown for installations tracked before selection reconciliation.';
