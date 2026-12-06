-- +goose Up
CREATE TABLE server_operation_cleanup_receipts (
 operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE,
 installation_id {{uuid "installation_id"}} NOT NULL,
 observed_at_ms bigint NOT NULL,
 PRIMARY KEY(operation_id,installation_id)
);
-- +goose Down
DROP TABLE server_operation_cleanup_receipts;
