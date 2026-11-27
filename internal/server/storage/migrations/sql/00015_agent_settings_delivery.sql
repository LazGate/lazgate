-- +goose Up
create table agent_settings_delivery (
 installation_id {{uuid "installation_id"}} not null primary key,
 bootstrap_payload text not null,
 scheduled_revision bigint not null,
 applied_revision bigint not null default 0
);
alter table node_runtime add column collection_interval_seconds integer not null default 30;
-- +goose Down
alter table node_runtime drop column collection_interval_seconds;
drop table agent_settings_delivery;
