-- +goose Up
CREATE TABLE server_operation_checkpoints (
 operation_id {{uuid "operation_id"}} NOT NULL PRIMARY KEY REFERENCES server_operations(id) ON DELETE CASCADE,
 version integer NOT NULL,
 payload text NOT NULL,
 lock_key text NOT NULL,
 attempt_id {{uuid "attempt_id"}} NOT NULL
);
CREATE TABLE server_operation_attempts (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE,
 number integer NOT NULL,
 initiator {{uuid "initiator"}} NOT NULL,
 started_at_ms bigint NOT NULL,
 step text NOT NULL,
 UNIQUE(operation_id,number)
);
CREATE TABLE server_operation_attempt_messages (
 message_id {{uuid "message_id"}} NOT NULL PRIMARY KEY,
 attempt_id {{uuid "attempt_id"}} NOT NULL REFERENCES server_operation_attempts(id) ON DELETE CASCADE
);
ALTER TABLE server_operation_actions ADD COLUMN attempt_id {{uuid "attempt_id"}};
-- +goose Down
ALTER TABLE server_operation_actions DROP COLUMN attempt_id;
DROP TABLE server_operation_attempt_messages;
DROP TABLE server_operation_attempts;
DROP TABLE server_operation_checkpoints;
