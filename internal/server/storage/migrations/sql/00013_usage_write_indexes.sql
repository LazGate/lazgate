-- +goose Up
-- Live reports use rollups + partial pending indexes; receipts use the scoped PK.
drop index idx_usage_records_time;
drop index idx_usage_records_instance_time;
drop index idx_usage_records_connection_time;
analyze usage_records;

-- +goose Down
create index idx_usage_records_time on usage_records(to_ms,from_ms);
create index idx_usage_records_instance_time on usage_records(node_instance_id,to_ms,from_ms);
create index idx_usage_records_connection_time on usage_records(connection_id,to_ms,from_ms);
analyze usage_records;
