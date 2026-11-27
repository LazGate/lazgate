-- +goose Up
CREATE TABLE ddns_hosts (
 name TEXT PRIMARY KEY,
 entry_id {{uuid "entry_id"}} NOT NULL REFERENCES ddns_entries(id),
 node_id {{uuid "node_id"}} NOT NULL,
 ipv4 TEXT NOT NULL,
 ipv6 TEXT NOT NULL,
 ready BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX ddns_hosts_entry ON ddns_hosts(entry_id);
-- +goose Down
DROP TABLE ddns_hosts;
