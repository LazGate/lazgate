-- +goose Up
CREATE TABLE ssh_host_keys (
    host TEXT NOT NULL,
    port INTEGER NOT NULL CHECK (port BETWEEN 1 AND 65535),
    public_key TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (host, port)
);

-- +goose Down
DROP TABLE ssh_host_keys;
