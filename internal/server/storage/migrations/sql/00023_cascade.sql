-- +goose Up
ALTER TABLE users ADD COLUMN "system_user" INTEGER NOT NULL DEFAULT 0 CHECK("system_user" IN (0,1));
CREATE TABLE cascade_host_identities (
 host_id {{uuid "host_id"}} PRIMARY KEY,
 machine_id TEXT NOT NULL
);
CREATE TABLE cascade_hosts (
 node_id {{uuid "node_id"}} PRIMARY KEY REFERENCES nodes(id),
 host_id {{uuid "host_id"}} NOT NULL REFERENCES cascade_host_identities(host_id),
 machine_id TEXT NOT NULL
);
CREATE INDEX cascade_hosts_host ON cascade_hosts(host_id);
CREATE TABLE cascade_links (
 id {{uuid "id"}} PRIMARY KEY,
 host_id {{uuid "host_id"}} NOT NULL,
 exit_node_id {{uuid "exit_node_id"}} NOT NULL REFERENCES nodes(id),
 protocol TEXT NOT NULL CHECK(protocol IN ('hysteria2', 'amneziawg')),
 user_id {{uuid "user_id"}} NOT NULL UNIQUE,
 connection_id {{uuid "connection_id"}} NOT NULL UNIQUE,
 UNIQUE(host_id, protocol)
);
CREATE TABLE cascade_memberships (
 node_id {{uuid "node_id"}} PRIMARY KEY REFERENCES nodes(id),
 link_id {{uuid "link_id"}} NOT NULL REFERENCES cascade_links(id),
 policy TEXT NOT NULL
);
CREATE INDEX cascade_memberships_link ON cascade_memberships(link_id);

-- +goose Down
DROP TABLE cascade_memberships;
DROP TABLE cascade_links;
DROP TABLE cascade_hosts;
DROP TABLE cascade_host_identities;
ALTER TABLE users DROP COLUMN "system_user";
