-- +goose Up
CREATE TABLE release_catalog (
 source text primary key,
 releases text not null default '[]',
 checked_ms bigint not null default 0,
 last_error text not null default ''
);
ALTER TABLE server_operations ADD COLUMN release_version text not null default '';
ALTER TABLE admin_notifications ADD COLUMN recipient_id {{uuid "recipient_id"}};
CREATE TABLE announced_panel_releases (
 admin_id {{uuid "admin_id"}} not null,
 version text not null,
 primary key(admin_id,version)
);

-- +goose Down
DROP TABLE announced_panel_releases;
ALTER TABLE admin_notifications DROP COLUMN recipient_id;
ALTER TABLE server_operations DROP COLUMN release_version;
DROP TABLE release_catalog;
