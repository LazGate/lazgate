-- +goose Up
ALTER TABLE server_operations ADD COLUMN wait_reason text NOT NULL DEFAULT '';
ALTER TABLE server_operations ADD COLUMN retry_at_ms bigint NOT NULL DEFAULT 0;
-- +goose Down
ALTER TABLE server_operations DROP COLUMN retry_at_ms;
ALTER TABLE server_operations DROP COLUMN wait_reason;
