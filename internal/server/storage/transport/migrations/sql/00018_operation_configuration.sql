-- +goose Up
CREATE TABLE server_operation_configurations (
 attempt_id {{uuid "attempt_id"}} NOT NULL PRIMARY KEY REFERENCES server_operation_attempts(id) ON DELETE CASCADE,
 version integer NOT NULL,
 configuration text NOT NULL,
 effective text,
 source_operation_id {{uuid "source_operation_id"}},
 outcome text NOT NULL DEFAULT '',
 confirmed text NOT NULL DEFAULT '{}'
);
-- +goose Down
DROP TABLE server_operation_configurations;
