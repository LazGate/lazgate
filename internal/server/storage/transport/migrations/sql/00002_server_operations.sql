-- +goose Up
create table server_operations (
  id {{uuid "id"}} not null primary key,
  node_id {{uuid "node_id"}} not null,
  node_name text not null,
  kind text not null,
  initiator {{uuid "initiator"}} not null,
  state text not null,
  current_step text not null,
  current_message_id {{uuid "current_message_id"}} not null unique,
  lock_key text unique,
  draft text not null default '',
  started_at_ms bigint not null,
  finished_at_ms bigint
);
create index server_operations_node on server_operations(node_id, started_at_ms);
create index server_operations_expiry on server_operations(finished_at_ms);

create table server_operation_results (
  message_id {{uuid "message_id"}} not null primary key,
  operation_id {{uuid "operation_id"}} not null references server_operations(id) on delete cascade,
  step text not null,
  state text not null,
  reason text not null,
  completed_at_ms bigint not null
);
create index server_operation_results_operation on server_operation_results(operation_id, completed_at_ms);

-- +goose Down
drop table server_operation_results;
drop table server_operations;
