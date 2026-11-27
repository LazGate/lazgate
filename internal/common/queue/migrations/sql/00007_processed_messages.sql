-- +goose Up
create table transport_processed_messages (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null check(status in ('processing','unprocessed','succeeded','failed')),
  result {{binary}},
  error text not null default '',
  processed_at_ms bigint not null,
  primary key(actor_id,id)
);
drop table transport_inbox_messages;
create index idx_transport_processed_cleanup on transport_processed_messages(status,type,processed_at_ms);
create index idx_transport_processed_type_time on transport_processed_messages(type,processed_at_ms);

-- +goose Down
create table transport_inbox_messages (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null,
  available_at_ms bigint not null,
  expiration_base_ms bigint not null check(expiration_base_ms > 0),
  created_at_ms bigint not null,
  terminal_at_ms bigint,
  payload {{binary}},
  result {{binary}},
  error text not null default '',
  primary key(actor_id,id)
);
drop table transport_processed_messages;
create index idx_transport_inbox_lease on transport_inbox_messages(actor_id,status,available_at_ms,id);
create index idx_transport_inbox_expiry on transport_inbox_messages(status,expiration_base_ms);
create index idx_transport_inbox_cleanup on transport_inbox_messages(status,type,terminal_at_ms);
