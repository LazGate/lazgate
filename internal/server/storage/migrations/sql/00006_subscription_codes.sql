-- +goose Up
CREATE TABLE subscription_code_counter (
 singleton integer PRIMARY KEY CHECK (singleton = 1),
 issued bigint NOT NULL CHECK (issued >= 0)
);
INSERT INTO subscription_code_counter(singleton, issued) VALUES (1, 0);

CREATE TABLE subscription_codes (
 token_hash {{binary32 "token_hash"}} NOT NULL PRIMARY KEY,
 code_hash {{binary32 "code_hash"}} NOT NULL UNIQUE,
 ordinal bigint NOT NULL UNIQUE CHECK (ordinal > 0),
 attempt integer NOT NULL CHECK (attempt >= 0)
);
-- +goose Down
DROP TABLE subscription_codes;
DROP TABLE subscription_code_counter;
