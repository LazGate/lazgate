-- +goose Up
ALTER TABLE server_operation_actions ADD COLUMN host text NOT NULL DEFAULT '';
ALTER TABLE server_operation_actions ADD COLUMN command text NOT NULL DEFAULT '';
ALTER TABLE server_operation_actions ADD COLUMN output text NOT NULL DEFAULT '';
ALTER TABLE server_operation_actions ADD COLUMN truncated integer NOT NULL DEFAULT 0;
-- +goose Down
ALTER TABLE server_operation_actions DROP COLUMN truncated;
ALTER TABLE server_operation_actions DROP COLUMN output;
ALTER TABLE server_operation_actions DROP COLUMN command;
ALTER TABLE server_operation_actions DROP COLUMN host;
