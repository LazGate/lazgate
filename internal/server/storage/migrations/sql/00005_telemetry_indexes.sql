-- +goose Up
create index idx_usage_records_time on usage_records(to_ms, from_ms);
create index idx_usage_records_instance_time on usage_records(node_instance_id, to_ms, from_ms);
create index idx_usage_records_connection_time on usage_records(connection_id, to_ms, from_ms);
drop index idx_usage_records_connection;

-- +goose Down
create index idx_usage_records_connection on usage_records(connection_id, request_id);
drop index idx_usage_records_connection_time;
drop index idx_usage_records_instance_time;
drop index idx_usage_records_time;
