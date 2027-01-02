-- +goose Up
ALTER TABLE node_runtime ADD COLUMN certificate_expires_at bigint;
ALTER TABLE node_runtime ADD COLUMN certificate_failed boolean NOT NULL DEFAULT false;
-- +goose Down
ALTER TABLE node_runtime DROP COLUMN certificate_failed;
ALTER TABLE node_runtime DROP COLUMN certificate_expires_at;
