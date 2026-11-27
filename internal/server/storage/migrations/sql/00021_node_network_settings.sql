-- +goose Up
CREATE TABLE node_network_settings (
 node_id {{uuid "node_id"}} PRIMARY KEY,
 settings TEXT NOT NULL
);
-- +goose Down
DROP TABLE node_network_settings;
