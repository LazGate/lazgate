-- Initial schema for clean installations.
-- +goose Up
-- +goose StatementBegin
CREATE TABLE auth_users (
  connection_id {{uuid "connection_id"}} not null primary key,
  native_auth_id text not null unique,
  native_meta json not null
);

CREATE TABLE sync_state (
  key text primary key,
  value text not null
);

CREATE TABLE connection_traffic_state (
 connection_id {{uuid "connection_id"}} not null primary key,
 observed_rx_bytes bigint not null,
 observed_tx_bytes bigint not null,
 observed_ms bigint not null,
 invocation_id {{uuid "invocation_id"}} not null
);

CREATE TABLE telemetry_reports (
 id {{uuid "id"}} not null primary key,
 type text not null,
 payload {{binary}} not null,
 observed_ms bigint not null,
 repair_at_ms bigint not null default 0
);

CREATE TABLE vpn_observation (
 id integer primary key,
 run_id {{uuid "run_id"}} not null,
 status text not null,
 started_ms bigint not null,
 observed_ms bigint not null
, heartbeat_interval_seconds integer not null default 20);

CREATE TABLE agent_settings (id integer primary key check(id=1), payload text not null);

CREATE INDEX telemetry_reports_repair on telemetry_reports(repair_at_ms, id);

CREATE INDEX telemetry_reports_expiry on telemetry_reports(observed_ms, id);


-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE "agent_settings";
DROP TABLE "vpn_observation";
DROP TABLE "telemetry_reports";
DROP TABLE "connection_traffic_state";
DROP TABLE "sync_state";
DROP TABLE "auth_users";
-- +goose StatementEnd
