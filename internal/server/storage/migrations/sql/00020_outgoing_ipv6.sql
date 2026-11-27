-- +goose Up
ALTER TABLE amneziawg_node_configs ADD COLUMN outgoing_ipv6 boolean NOT NULL DEFAULT false;
-- +goose Down
ALTER TABLE amneziawg_node_configs DROP COLUMN outgoing_ipv6;
