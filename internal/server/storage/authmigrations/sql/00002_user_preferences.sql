-- +goose Up
CREATE TABLE user_preferences (
    identity_id {{uuid "identity_id"}} NOT NULL PRIMARY KEY REFERENCES auth_identities(id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('ru', 'en'))
);

-- +goose Down
DROP TABLE user_preferences;
