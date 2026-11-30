-- When an attached CLI last sent its heartbeat, which counts as a
-- person's activity for the idle stop. Written only by SetHeartbeat,
-- never by the row's update, and never moves updated_at.
--
-- @decision(DL-216)

-- +goose Up
alter table sessions add column last_heartbeat_at timestamptz;

-- +goose Down
alter table sessions drop column last_heartbeat_at;
