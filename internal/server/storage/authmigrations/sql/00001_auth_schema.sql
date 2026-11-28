-- Initial schema for clean installations.
-- +goose Up
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS admin_invites (
  id {{uuid "id"}} not null primary key,
  token_hash {{binary32 "token_hash"}} not null unique,
  code_hash text not null,
  role text not null,
  status text not null,
  expires_at text not null,
  invited_by_identity_id {{uuid "invited_by_identity_id"}},
  invited_by_login_snapshot text not null default '',
  used_by_identity_id {{uuid "used_by_identity_id"}},
  used_at text,
  revoked_at text,
  note text not null default '',
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS admin_profiles (
  id {{uuid "id"}} not null primary key,
  identity_id {{uuid "identity_id"}} not null unique,
  role text not null,
  status text not null,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS auth_credentials (
  id {{uuid "id"}} not null primary key,
  identity_id {{uuid "identity_id"}} not null,
  type text not null,
  secret_hash text not null,
  failed_attempts integer not null default 0,
  locked_until text,
  status text not null,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS auth_identities (
  id {{uuid "id"}} not null primary key,
  kind text not null,
  login text not null,
  display_name text not null default '',
  user_id {{uuid "user_id"}},
  status text not null,
  must_change_password integer not null default 0,
  verified_at text,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS auth_recovery_codes (
  id {{uuid "id"}} not null primary key,
  identity_id {{uuid "identity_id"}} not null,
  code_hash {{binary32 "code_hash"}} not null,
  status text not null,
  used_at text,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS auth_refresh_tokens (
  id {{uuid "id"}} not null primary key,
  token_hash {{binary32 "token_hash"}} not null unique,
  session_id {{uuid "session_id"}} not null,
  identity_id {{uuid "identity_id"}} not null,
  family_id {{uuid "family_id"}} not null,
  status text not null,
  expires_at text,
  absolute_expires_at text,
  rotated_at text,
  last_used_at text,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS auth_sessions (
  id {{uuid "id"}} not null primary key,
  identity_id {{uuid "identity_id"}} not null,
  user_id {{uuid "user_id"}},
  token_hash {{binary32 "token_hash"}} not null unique,
  refresh_token_hash {{binary32 "refresh_token_hash"}},
  refresh_expires_at text,
  refresh_absolute_until text,
  status text not null,
  expires_at text,
  last_used_at text,
  last_seen_at text,
  online_until text,
  created_at text not null,
  updated_at text not null
);

CREATE TABLE IF NOT EXISTS "user_preferences" (
    identity_id {{uuid "identity_id"}} NOT NULL PRIMARY KEY REFERENCES auth_identities(id) ON DELETE CASCADE,
    language TEXT NOT NULL DEFAULT 'system' CHECK (language IN ('ru', 'en', 'system')),
    theme TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('light', 'dark', 'system'))
);

CREATE UNIQUE INDEX IF NOT EXISTS auth_credentials_identity_type_unique_active
on auth_credentials(identity_id, type)
where status != 'deleted';

CREATE UNIQUE INDEX IF NOT EXISTS auth_identities_admin_login_unique_active
on auth_identities(login)
where kind = 'admin' and status = 'active';

CREATE INDEX IF NOT EXISTS idx_admin_invites_invited_by
on admin_invites(invited_by_identity_id, status);

CREATE INDEX IF NOT EXISTS idx_admin_invites_status_expires
on admin_invites(status, expires_at);

CREATE INDEX IF NOT EXISTS idx_auth_credentials_identity
on auth_credentials(identity_id);

CREATE INDEX IF NOT EXISTS idx_auth_identities_user_login_user
on auth_identities(kind, login, user_id);

CREATE INDEX IF NOT EXISTS idx_auth_recovery_codes_identity
on auth_recovery_codes(identity_id, status);

CREATE INDEX IF NOT EXISTS idx_auth_refresh_tokens_family_status
on auth_refresh_tokens(family_id, status);

CREATE INDEX IF NOT EXISTS idx_auth_refresh_tokens_session_status
on auth_refresh_tokens(session_id, status);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_identity_status
on auth_sessions(identity_id, status);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_presence
on auth_sessions(identity_id, status, online_until);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_cleanup_expiry ON auth_sessions(coalesce(refresh_expires_at, expires_at));

CREATE INDEX IF NOT EXISTS idx_auth_sessions_cleanup_absolute ON auth_sessions(refresh_absolute_until);

CREATE INDEX IF NOT EXISTS idx_auth_sessions_cleanup_revoked ON auth_sessions(updated_at) WHERE status = 'deleted';


-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE "user_preferences";
DROP TABLE "auth_sessions";
DROP TABLE "auth_refresh_tokens";
DROP TABLE "auth_recovery_codes";
DROP TABLE "auth_identities";
DROP TABLE "auth_credentials";
DROP TABLE "admin_profiles";
DROP TABLE "admin_invites";
-- +goose StatementEnd
