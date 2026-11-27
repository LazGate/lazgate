-- +goose Up
create table agent_settings (id integer primary key check(id=1), payload text not null);
alter table vpn_observation add column heartbeat_interval_seconds integer not null default 20;
-- +goose Down
alter table vpn_observation drop column heartbeat_interval_seconds;
drop table agent_settings;
