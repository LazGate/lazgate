-- +goose Up
CREATE TABLE application_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    payload TEXT NOT NULL
);
CREATE INDEX audit_logs_page ON audit_logs(created_at, id);

-- +goose Down
DROP INDEX audit_logs_page;
DROP TABLE application_settings;
