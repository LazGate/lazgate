-- +goose Up
CREATE TABLE user_activity (
    user_id {{uuid "user_id"}} NOT NULL PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    last_seen_ms BIGINT NOT NULL
);
INSERT INTO user_activity(user_id, last_seen_ms)
SELECT c.user_id, MAX(u.to_ms) FROM usage_records u
JOIN connections c ON c.id = u.connection_id GROUP BY c.user_id;

-- +goose Down
DROP TABLE user_activity;
