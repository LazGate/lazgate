-- +goose Up
create table telemetry_settings (id integer primary key, timezone text not null);
alter table usage_records add column aggregated boolean not null default false;
create index usage_records_unaggregated on usage_records(received_at_ms,request_id,connection_id) where aggregated=false;
create index usage_records_pending_time on usage_records(from_ms) where aggregated=false;
create index usage_records_retention on usage_records(received_at_ms) where aggregated=true;
create index status_intervals_retention on node_status_intervals(ended_at_ms) where ended_at_ms is not null;
create table traffic_hourly (
 user_id {{uuid "user_id"}} not null references users(id), node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 bucket_start_ms bigint not null, bucket_end_ms bigint not null,
 rx_bytes bigint not null, tx_bytes bigint not null, connections_json text not null,
 aggregated boolean not null default false,
 primary key(bucket_start_ms,user_id,node_instance_id)
);
create table traffic_daily (
 user_id {{uuid "user_id"}} not null references users(id), node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 bucket_start_ms bigint not null, bucket_end_ms bigint not null,
 rx_bytes bigint not null, tx_bytes bigint not null, connections_json text not null,
 aggregated boolean not null default false,
 primary key(bucket_start_ms,user_id,node_instance_id)
);
create table traffic_monthly (
 user_id {{uuid "user_id"}} not null references users(id), node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 bucket_start_ms bigint not null, bucket_end_ms bigint not null,
 rx_bytes bigint not null, tx_bytes bigint not null, connections_json text not null,
 primary key(bucket_start_ms,user_id,node_instance_id)
);
create index traffic_hourly_pending on traffic_hourly(bucket_end_ms) where aggregated=false;
create index traffic_daily_pending on traffic_daily(bucket_end_ms) where aggregated=false;
create index traffic_hourly_user on traffic_hourly(user_id,bucket_start_ms);
create index traffic_daily_user on traffic_daily(user_id,bucket_start_ms);
create index traffic_monthly_user on traffic_monthly(user_id,bucket_start_ms);
create index traffic_hourly_node on traffic_hourly(node_instance_id,bucket_start_ms);
create index traffic_daily_node on traffic_daily(node_instance_id,bucket_start_ms);
create index traffic_monthly_node on traffic_monthly(node_instance_id,bucket_start_ms);
-- +goose Down
drop table traffic_monthly;
drop table traffic_daily;
drop table traffic_hourly;
drop index status_intervals_retention;
drop index usage_records_retention;
drop index usage_records_unaggregated;
drop index usage_records_pending_time;
alter table usage_records drop column aggregated;
drop table telemetry_settings;
