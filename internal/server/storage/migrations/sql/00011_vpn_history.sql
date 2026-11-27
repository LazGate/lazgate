-- +goose Up
create table vpn_state_intervals (
 id {{uuid "id"}} not null primary key,
 agent_installation_id {{uuid "agent_installation_id"}} not null,
 node_instance_id {{uuid "node_instance_id"}} not null,
 status text not null,
 started_at_ms bigint not null,
 ended_at_ms bigint not null,
 check(ended_at_ms > started_at_ms)
);
create index vpn_state_window on vpn_state_intervals(node_instance_id,started_at_ms,ended_at_ms);
create index vpn_state_retention on vpn_state_intervals(ended_at_ms);
-- +goose Down
drop table vpn_state_intervals;
