-- +goose Up
alter table connection_traffic_state add column request_created_ms bigint;

-- +goose Down
alter table connection_traffic_state drop column request_created_ms;
