-- +goose Up
ALTER TABLE amneziawg_node_configs ADD COLUMN protect_internal BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE amneziawg_node_configs DROP COLUMN protect_internal;
