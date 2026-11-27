-- +goose Up
-- +goose StatementBegin
create table server_events_bigint (
  id {{uuid "id"}} not null primary key,
  topic text not null,
  status text not null,
  type text not null,
  entity_type text not null default '',
  entity_id {{uuid "entity_id"}},
  actor text not null default '',
  message text not null default '',
  payload_json text not null default '{}',
  created_at_ms bigint not null,
  delivered_at_ms bigint,
  expires_at_ms bigint
);
insert into server_events_bigint
  (id, topic, status, type, entity_type, entity_id, actor, message, payload_json, created_at_ms, delivered_at_ms, expires_at_ms)
select id, topic, status, type, entity_type, entity_id, actor, message, payload_json, created_at_ms, delivered_at_ms, expires_at_ms
from server_events;
drop table server_events;
alter table server_events_bigint rename to server_events;
create index idx_server_events_pending on server_events(topic, status, created_at_ms, id);
create index idx_server_events_expiry on server_events(expires_at_ms, status);
-- +goose StatementEnd

-- +goose Down
-- Retain bigint: narrowing timestamps would lose existing millisecond values.
select 1;
