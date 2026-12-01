-- +goose Up
ALTER TABLE server_operations ADD COLUMN snapshot text NOT NULL DEFAULT 'null';
-- +goose Down
ALTER TABLE server_operations DROP COLUMN snapshot;
