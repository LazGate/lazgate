-- +goose Up
CREATE TABLE ddns_entries (
    id {{uuid "id"}} PRIMARY KEY,
    name TEXT NOT NULL,
    provider TEXT NOT NULL,
    domain TEXT NOT NULL,
    subdomain TEXT NOT NULL,
    zone_id BIGINT NOT NULL,
    token_encrypted TEXT NOT NULL,
    checked_ms BIGINT NOT NULL,
    UNIQUE(provider, domain, subdomain)
);
CREATE TABLE ddns_default (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    entry_id {{uuid "entry_id"}} NOT NULL REFERENCES ddns_entries(id)
);

-- +goose Down
DROP TABLE ddns_default;
DROP TABLE ddns_entries;
