-- +goose Up
alter table application_settings add column revision bigint not null default 1;
alter table node_runtime add column heartbeat_interval_seconds integer not null default 20;
-- +goose Down
alter table node_runtime drop column heartbeat_interval_seconds;
alter table application_settings drop column revision;
