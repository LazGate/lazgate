-- +goose Up
ALTER TABLE server_operation_actions ADD COLUMN kind text NOT NULL DEFAULT 'ssh';
ALTER TABLE server_operation_actions ADD COLUMN http_status integer NOT NULL DEFAULT 0;
-- +goose Down
ALTER TABLE server_operation_actions DROP COLUMN http_status;
ALTER TABLE server_operation_actions DROP COLUMN kind;
