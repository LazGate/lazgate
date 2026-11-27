-- +goose Up
CREATE TABLE masque_connection_materials (
 connection_id {{uuid "connection_id"}} PRIMARY KEY REFERENCES connections(id),
 password_encrypted TEXT NOT NULL,
 password_hash TEXT NOT NULL,
 public_key_spki TEXT NOT NULL DEFAULT '',
 certificate_encrypted TEXT NOT NULL DEFAULT '',
 private_key_encrypted TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE TABLE masque_node_configs (
 node_id {{uuid "node_id"}} PRIMARY KEY REFERENCES nodes(id),
 endpoint_host TEXT NOT NULL,
 settings_encrypted TEXT NOT NULL,
 outgoing_ipv6 INTEGER NOT NULL,
 client_ca_pem TEXT NOT NULL,
 client_ca_key_encrypted TEXT NOT NULL,
 config_version_ms BIGINT NOT NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
-- +goose Down
DROP TABLE masque_node_configs;
DROP TABLE masque_connection_materials;
