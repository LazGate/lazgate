-- +goose Up
-- Remove experimental local ownership; only the VPS marker establishes ownership.
DROP TABLE IF EXISTS server_operation_heads;
DROP TABLE IF EXISTS server_operation_scopes;
ALTER TABLE server_operation_checkpoints ADD COLUMN marker_initial_message_id {{uuid "marker_initial_message_id"}};
-- Existing rows deliberately stay NULL: no invented remote ownership for legacy operations.
-- +goose Down
ALTER TABLE server_operation_checkpoints DROP COLUMN marker_initial_message_id;
