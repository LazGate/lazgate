-- +goose Up
-- +goose StatementBegin
create table transport_outbox_messages_new (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null,
  available_at_ms bigint not null,
  expires_at_ms bigint not null check(expires_at_ms > 0),
  created_at_ms bigint not null,
  terminal_at_ms bigint,
  payload {{binary}},
  result {{binary}},
  error text not null default '',
  primary key(actor_id,id)
);
insert into transport_outbox_messages_new(actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms,terminal_at_ms,payload,result,error)
select actor_id,id,type,status,available_at_ms,
coalesce(expires_at_ms,created_at_ms + case when type='traffic_batch' then 1209600000 when type like 'settings.%' then 172800000 else 3600000 end),
created_at_ms,case when status in ('applied','acked','failed','expired','superseded') then created_at_ms else null end,payload,result,error from transport_outbox_messages;
drop table transport_outbox_messages;
alter table transport_outbox_messages_new rename to transport_outbox_messages;
create index idx_transport_outbox_lease on transport_outbox_messages(actor_id,status,available_at_ms,id);
create index idx_transport_outbox_expiry on transport_outbox_messages(status,expires_at_ms);
create index idx_transport_outbox_cleanup on transport_outbox_messages(status,type,terminal_at_ms);
create table transport_inbox_messages_new (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null,
  available_at_ms bigint not null,
  expires_at_ms bigint not null check(expires_at_ms > 0),
  created_at_ms bigint not null,
  terminal_at_ms bigint,
  payload {{binary}},
  result {{binary}},
  error text not null default '',
  primary key(actor_id,id)
);
insert into transport_inbox_messages_new(actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms,terminal_at_ms,payload,result,error)
select actor_id,id,type,status,available_at_ms,
coalesce(expires_at_ms,created_at_ms + case when type='traffic_batch' then 1209600000 when type like 'settings.%' then 172800000 else 3600000 end),
created_at_ms,case when status in ('applied','acked','failed','expired','superseded') then created_at_ms else null end,payload,result,error from transport_inbox_messages;
drop table transport_inbox_messages;
alter table transport_inbox_messages_new rename to transport_inbox_messages;
create index idx_transport_inbox_lease on transport_inbox_messages(actor_id,status,available_at_ms,id);
create index idx_transport_inbox_expiry on transport_inbox_messages(status,expires_at_ms);
create index idx_transport_inbox_cleanup on transport_inbox_messages(status,type,terminal_at_ms);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
create table transport_outbox_messages_new (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null,
  available_at_ms bigint not null,
  expires_at_ms bigint,
  created_at_ms bigint not null,
  payload {{binary}},
  result {{binary}},
  error text not null default '',
  primary key(actor_id,id)
);
insert into transport_outbox_messages_new(actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms,payload,result,error)
select actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms,payload,result,error from transport_outbox_messages;
drop table transport_outbox_messages;
alter table transport_outbox_messages_new rename to transport_outbox_messages;
create index idx_transport_outbox_lease on transport_outbox_messages(actor_id,status,available_at_ms,id);
create index idx_transport_outbox_expiry on transport_outbox_messages(status,expires_at_ms);
create index idx_transport_outbox_cleanup on transport_outbox_messages(status,type,created_at_ms);
create table transport_inbox_messages_new (
  actor_id {{uuid "actor_id"}} not null,
  id {{uuid "id"}} not null,
  type text not null,
  status text not null,
  available_at_ms bigint not null,
  expires_at_ms bigint,
  created_at_ms bigint not null,
  payload {{binary}},
  result {{binary}},
  error text not null default '',
  primary key(actor_id,id)
);
insert into transport_inbox_messages_new(actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms,payload,result,error)
select actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms,payload,result,error from transport_inbox_messages;
drop table transport_inbox_messages;
alter table transport_inbox_messages_new rename to transport_inbox_messages;
create index idx_transport_inbox_lease on transport_inbox_messages(actor_id,status,available_at_ms,id);
create index idx_transport_inbox_expiry on transport_inbox_messages(status,expires_at_ms);
create index idx_transport_inbox_cleanup on transport_inbox_messages(status,type,created_at_ms);
-- +goose StatementEnd
