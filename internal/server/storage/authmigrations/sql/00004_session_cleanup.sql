-- +goose Up
CREATE INDEX idx_auth_sessions_cleanup_expiry ON auth_sessions(coalesce(refresh_expires_at, expires_at));
CREATE INDEX idx_auth_sessions_cleanup_absolute ON auth_sessions(refresh_absolute_until);
CREATE INDEX idx_auth_sessions_cleanup_revoked ON auth_sessions(updated_at) WHERE status = 'deleted';

-- +goose Down
DROP INDEX idx_auth_sessions_cleanup_revoked;
DROP INDEX idx_auth_sessions_cleanup_absolute;
DROP INDEX idx_auth_sessions_cleanup_expiry;
