-- +goose Up
CREATE TABLE ddns_plans (
 id {{uuid "id"}} NOT NULL PRIMARY KEY,
 name text NOT NULL,
 node_id {{uuid "node_id"}},
 active boolean NOT NULL DEFAULT FALSE,
 retained boolean NOT NULL DEFAULT FALSE,
 observed_ms bigint NOT NULL,
 payload text NOT NULL
);
CREATE UNIQUE INDEX ddns_active_plan_name ON ddns_plans(name) WHERE active=TRUE;
-- +goose Down
DROP TABLE ddns_plans;
