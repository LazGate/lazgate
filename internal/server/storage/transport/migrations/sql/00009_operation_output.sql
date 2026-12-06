-- +goose Up
ALTER TABLE server_operation_actions ADD COLUMN full_output integer NOT NULL DEFAULT 0;
CREATE TABLE server_operation_journal_cursors (
 operation_id {{uuid "operation_id"}} PRIMARY KEY REFERENCES server_operations(id) ON DELETE CASCADE,
 sequence bigint NOT NULL
);
CREATE TABLE server_operation_output_chunks (
 operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE,
 sequence bigint NOT NULL,
 action_id {{uuid "action_id"}} NOT NULL REFERENCES server_operation_actions(id) ON DELETE CASCADE,
 output text NOT NULL,
 PRIMARY KEY(operation_id,sequence)
);
CREATE INDEX server_operation_output_action ON server_operation_output_chunks(operation_id,action_id,sequence);
-- +goose Down
DROP TABLE server_operation_output_chunks;
DROP TABLE server_operation_journal_cursors;
ALTER TABLE server_operation_actions DROP COLUMN full_output;
