-- +goose Up
alter table node_online_connections add column received_at_ms bigint not null default 0;
create index idx_node_online_received on node_online_connections(received_at_ms);

-- +goose Down
drop index idx_node_online_received;
alter table node_online_connections drop column received_at_ms;
