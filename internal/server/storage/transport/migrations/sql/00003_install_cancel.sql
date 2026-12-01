-- +goose Up
ALTER TABLE server_operations ADD COLUMN cancel_requested integer NOT NULL DEFAULT 0;
-- +goose Down
ALTER TABLE server_operations DROP COLUMN cancel_requested;
