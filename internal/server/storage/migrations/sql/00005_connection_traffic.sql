-- +goose Up
CREATE INDEX usage_records_connection_time ON usage_records(connection_id,from_ms);
CREATE TABLE connection_traffic_archive (
 connection_id {{uuid "connection_id"}} NOT NULL REFERENCES connections(id),
 start_ms bigint NOT NULL,
 rx_bytes bigint NOT NULL,
 tx_bytes bigint NOT NULL,
 PRIMARY KEY(connection_id,start_ms)
);
CREATE INDEX connection_traffic_expiry ON connection_traffic_archive(start_ms);
-- +goose Down
DROP TABLE connection_traffic_archive;
DROP INDEX usage_records_connection_time;
