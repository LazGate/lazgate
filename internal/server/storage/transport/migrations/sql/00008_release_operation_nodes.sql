-- +goose Up
CREATE TABLE server_operation_related_nodes (
 operation_id {{uuid "operation_id"}} NOT NULL REFERENCES server_operations(id) ON DELETE CASCADE,
 node_id {{uuid "node_id"}} NOT NULL,
 PRIMARY KEY(operation_id,node_id)
);
CREATE INDEX server_operation_related_nodes_node ON server_operation_related_nodes(node_id);
-- +goose Down
DROP TABLE server_operation_related_nodes;
