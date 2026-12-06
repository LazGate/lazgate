-- +goose Up
-- Legacy operations may already have reached the VPS: never invent permission.
ALTER TABLE server_operation_checkpoints ADD COLUMN marker_claim_started INTEGER NOT NULL DEFAULT 1;
-- +goose Down
ALTER TABLE server_operation_checkpoints DROP COLUMN marker_claim_started;
