-- +goose Up
CREATE TABLE cascades (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 node_id {{uuid "node_id"}} NOT NULL UNIQUE REFERENCES nodes(id),
 link_id {{uuid "link_id"}} NOT NULL REFERENCES cascade_links(id),
 name TEXT NOT NULL,
 policy TEXT NOT NULL,
 created_at_ms BIGINT NOT NULL,
 updated_at_ms BIGINT NOT NULL
);
INSERT INTO cascades(id,node_id,link_id,name,policy,created_at_ms,updated_at_ms)
 SELECT m.node_id,m.node_id,m.link_id,n.name,m.policy,0,0 FROM cascade_memberships m JOIN nodes n ON n.id=m.node_id;
DROP TABLE cascade_memberships;
CREATE INDEX cascades_link ON cascades(link_id);

-- +goose Down
CREATE TABLE cascade_memberships (
 node_id {{uuid "node_id"}} PRIMARY KEY REFERENCES nodes(id),
 link_id {{uuid "link_id"}} NOT NULL REFERENCES cascade_links(id),
 policy TEXT NOT NULL
);
INSERT INTO cascade_memberships(node_id,link_id,policy) SELECT node_id,link_id,policy FROM cascades;
DROP TABLE cascades;
CREATE INDEX cascade_memberships_link ON cascade_memberships(link_id);
