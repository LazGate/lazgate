-- +goose Up
ALTER TABLE server_operation_checkpoints ADD COLUMN marker_claim_baselines TEXT NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE server_operation_checkpoints DROP COLUMN marker_claim_baselines;
