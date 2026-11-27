-- +goose Up
ALTER TABLE amneziawg_node_configs ADD COLUMN blocked_countries_json TEXT NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE amneziawg_node_configs DROP COLUMN blocked_countries_json;
