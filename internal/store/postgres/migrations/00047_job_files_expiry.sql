-- When a finished report job's collected files were deleted under
-- reports.retention. Written only by ExpireJobFiles, in the statement
-- that deletes them, never by the row's create or update. The index is
-- what that pass reads: finished report jobs not yet expired, oldest
-- first.
--
-- @decision(DL-234)

-- +goose Up
alter table jobs add column files_expired_at timestamptz;

create index jobs_files_unexpired on jobs (coalesce(stopped_at, updated_at), id)
    where kind = 'report' and files_expired_at is null
      and state in ('succeeded', 'failed', 'cancelled');

-- +goose Down
drop index jobs_files_unexpired;
alter table jobs drop column files_expired_at;
