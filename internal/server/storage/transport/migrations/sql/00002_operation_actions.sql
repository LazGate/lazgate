-- +goose Up
CREATE TABLE server_operation_actions (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE,
 name text NOT NULL,
 step text NOT NULL,
 executor text NOT NULL,
 state text NOT NULL,
 started_at_ms bigint NOT NULL,
 finished_at_ms bigint NOT NULL,
 exit_code integer
);
CREATE INDEX server_operation_actions_order ON server_operation_actions(operation_id, started_at_ms, id);
-- +goose Down
DROP TABLE server_operation_actions;
