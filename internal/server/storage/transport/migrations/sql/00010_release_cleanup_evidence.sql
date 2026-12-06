-- +goose Up
ALTER TABLE server_operation_resources ADD COLUMN cleaned_at_ms BIGINT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE server_operation_resources DROP COLUMN cleaned_at_ms;
