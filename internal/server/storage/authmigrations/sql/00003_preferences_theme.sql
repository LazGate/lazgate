-- +goose Up
CREATE TABLE user_preferences_next (
    identity_id {{uuid "identity_id"}} NOT NULL PRIMARY KEY REFERENCES auth_identities(id) ON DELETE CASCADE,
    language TEXT NOT NULL DEFAULT 'system' CHECK (language IN ('ru', 'en', 'system')),
    theme TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('light', 'dark', 'system'))
);
INSERT INTO user_preferences_next(identity_id, language)
SELECT identity_id, language FROM user_preferences;
DROP TABLE user_preferences;
ALTER TABLE user_preferences_next RENAME TO user_preferences;

-- +goose Down
CREATE TABLE user_preferences_previous (
    identity_id {{uuid "identity_id"}} NOT NULL PRIMARY KEY REFERENCES auth_identities(id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN ('ru', 'en'))
);
INSERT INTO user_preferences_previous(identity_id, language)
SELECT identity_id, CASE WHEN language = 'system' THEN 'ru' ELSE language END FROM user_preferences;
DROP TABLE user_preferences;
ALTER TABLE user_preferences_previous RENAME TO user_preferences;
