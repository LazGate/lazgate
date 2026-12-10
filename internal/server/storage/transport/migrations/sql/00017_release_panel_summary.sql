-- +goose Up
ALTER TABLE release_catalog ADD COLUMN panel_summary text not null default '{}';

-- +goose Down
ALTER TABLE release_catalog DROP COLUMN panel_summary;
