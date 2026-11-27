-- +goose Up
CREATE TABLE server_operation_resources (
  node_id {{uuid "node_id"}} PRIMARY KEY,
  operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE
);
CREATE INDEX server_operation_resources_operation ON server_operation_resources(operation_id);
INSERT INTO server_operation_resources(node_id, operation_id)
SELECT node_id, id FROM server_operations WHERE lock_key IS NOT NULL AND kind <> 'agent.settings';

-- +goose Down
DROP TABLE server_operation_resources;
