-- +goose Up
ALTER TABLE agent_settings_delivery ADD COLUMN applied_payload text;
-- +goose Down
ALTER TABLE agent_settings_delivery DROP COLUMN applied_payload;
