-- +goose Up
ALTER TABLE ddns_entries ADD COLUMN zone_ref TEXT NOT NULL DEFAULT '';
UPDATE ddns_entries SET zone_ref = CAST(zone_id AS TEXT);
ALTER TABLE ddns_entries DROP COLUMN zone_id;

-- +goose Down
ALTER TABLE ddns_entries ADD COLUMN zone_id BIGINT NOT NULL DEFAULT 0;
UPDATE ddns_entries SET zone_id = CAST(zone_ref AS BIGINT) WHERE provider = 'dynv6';
ALTER TABLE ddns_entries DROP COLUMN zone_ref;
