-- +goose Up
create table usage_records_scoped (
 request_id {{uuid "request_id"}} not null,
 connection_id {{uuid "connection_id"}} not null references connections(id),
 node_instance_id {{uuid "node_instance_id"}} not null references node_instances(id),
 from_ms bigint not null,
 to_ms bigint not null,
 received_at_ms bigint not null,
 tx_bytes bigint not null check(tx_bytes >= 0),
 rx_bytes bigint not null check(rx_bytes >= 0),
 aggregated boolean not null default false,
 primary key(node_instance_id,request_id,connection_id)
);
insert into usage_records_scoped select request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,tx_bytes,rx_bytes,aggregated from usage_records;
drop table usage_records;
alter table usage_records_scoped rename to usage_records;
create index idx_usage_records_time on usage_records(to_ms,from_ms);
create index idx_usage_records_instance_time on usage_records(node_instance_id,to_ms,from_ms);
create index idx_usage_records_connection_time on usage_records(connection_id,to_ms,from_ms);
create index usage_records_unaggregated on usage_records(received_at_ms,node_instance_id,request_id,connection_id) where aggregated=false;
create index usage_records_pending_time on usage_records(from_ms) where aggregated=false;
create index usage_records_retention on usage_records(received_at_ms) where aggregated=true;

create table vpn_state_intervals_scoped (
 id {{uuid "id"}} not null,
 agent_installation_id {{uuid "agent_installation_id"}} not null,
 node_instance_id {{uuid "node_instance_id"}} not null,
 status text not null,
 started_at_ms bigint not null,
 ended_at_ms bigint not null,
 primary key(node_instance_id,id),
 check(ended_at_ms > started_at_ms)
);
insert into vpn_state_intervals_scoped select id,agent_installation_id,node_instance_id,status,started_at_ms,ended_at_ms from vpn_state_intervals;
drop table vpn_state_intervals;
alter table vpn_state_intervals_scoped rename to vpn_state_intervals;
create index vpn_state_window on vpn_state_intervals(node_instance_id,started_at_ms,ended_at_ms);
create index vpn_state_retention on vpn_state_intervals(ended_at_ms,node_instance_id,id);

-- Rebuilt tables lose planner statistics; retain selective partial-index plans.
analyze usage_records;
analyze vpn_state_intervals;

