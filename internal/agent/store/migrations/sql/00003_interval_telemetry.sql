-- +goose Up
-- No compatibility with the accumulator schema: refuse to silently discard
-- observations or re-count existing VPN counters on an in-place upgrade.
create table telemetry_clean_install_guard (existing_rows bigint check(existing_rows = 0));
insert into telemetry_clean_install_guard select count(*) from connection_traffic_state;
drop table telemetry_clean_install_guard;
drop table connection_traffic_state;
create table connection_traffic_state (
 connection_id {{uuid "connection_id"}} not null primary key,
 observed_rx_bytes bigint not null,
 observed_tx_bytes bigint not null,
 observed_ms bigint not null,
 invocation_id {{uuid "invocation_id"}} not null
);
create table telemetry_reports (
 id {{uuid "id"}} not null primary key,
 type text not null,
 payload {{binary}} not null,
 observed_ms bigint not null,
 repair_at_ms bigint not null default 0
);
create index telemetry_reports_repair on telemetry_reports(repair_at_ms, id);
create index telemetry_reports_expiry on telemetry_reports(observed_ms, id);
create table vpn_observation (
 id integer primary key,
 run_id {{uuid "run_id"}} not null,
 status text not null,
 started_ms bigint not null,
 observed_ms bigint not null
);

-- +goose Down
drop table vpn_observation;
drop table telemetry_reports;
-- The former accumulator cannot be reconstructed from interval reports.
