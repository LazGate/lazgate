-- Initial schema for clean installations.
-- +goose Up
-- +goose StatementBegin
CREATE TABLE server_operations (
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

CREATE TABLE server_operation_results (
  message_id {{uuid "message_id"}} not null primary key,
  operation_id {{uuid "operation_id"}} not null references server_operations(id) on delete cascade,
  step text not null,
  state text not null,
  reason text not null,
  completed_at_ms bigint not null
);

CREATE TABLE "server_events" (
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

CREATE TABLE server_problems (
  id {{uuid "id"}} not null primary key,
  correlation_key text unique,
  kind text not null,
  subject text not null,
  node_id {{uuid "node_id"}},
  operation_id {{uuid "operation_id"}},
  detail text not null,
  state text not null check(state in ('active','resolved','closed')),
  first_ms bigint not null,
  last_ms bigint not null,
  occurrences bigint not null,
  closed_ms bigint,
  closed_by text not null default '',
  resolution text not null default '',
  is_condition integer not null default 0,
  observation_token text not null default ''
);

CREATE TABLE server_problem_suppressions (
  correlation_key text not null primary key
);

CREATE TABLE server_availability (id integer primary key check(id=1), payload text not null);

CREATE TABLE admin_notifications (
 id {{uuid "id"}} not null primary key,
 source_key text not null unique,
 kind text not null,
 phase text not null,
 subject text not null,
 problem_id {{uuid "problem_id"}},
 node_id {{uuid "node_id"}},
 operation_id {{uuid "operation_id"}},
 created_ms bigint not null
);

CREATE TABLE admin_notification_reads (
 notification_id {{uuid "notification_id"}} not null references admin_notifications(id) on delete cascade,
 admin_id {{uuid "admin_id"}} not null,
 primary key(admin_id,notification_id)
);

CREATE TABLE server_operation_resources (
  node_id {{uuid "node_id"}} PRIMARY KEY,
  operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE
);

CREATE INDEX server_operations_node on server_operations(node_id, started_at_ms);

CREATE INDEX server_operations_expiry on server_operations(finished_at_ms);

CREATE INDEX server_operation_results_operation on server_operation_results(operation_id, completed_at_ms);

CREATE INDEX idx_server_events_pending on server_events(topic, status, created_at_ms, id);

CREATE INDEX idx_server_events_expiry on server_events(expires_at_ms, status);

CREATE INDEX server_problems_order on server_problems(state,last_ms,id);

CREATE INDEX server_problems_expiry on server_problems(closed_ms);

CREATE INDEX admin_notifications_order on admin_notifications(created_ms,id);

CREATE INDEX admin_notification_reads_notification on admin_notification_reads(notification_id);

CREATE INDEX server_operation_resources_operation ON server_operation_resources(operation_id);


-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE "server_operation_resources";
DROP TABLE "admin_notification_reads";
DROP TABLE "admin_notifications";
DROP TABLE "server_availability";
DROP TABLE "server_problem_suppressions";
DROP TABLE "server_problems";
DROP TABLE "server_events";
DROP TABLE "server_operation_results";
DROP TABLE "server_operations";
-- +goose StatementEnd
