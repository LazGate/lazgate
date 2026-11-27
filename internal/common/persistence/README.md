# Shared Persistence

`Dialect` belongs to each store, not to the process. Server PostgreSQL and agent
SQLite stores can coexist without changing global migration configuration.

Migration execution uses a separate Goose Provider for each invocation. Embedded
SQL migrations are scoped with `fs.Sub`; global Go migration registration is
disabled. Each migration set retains its own version table:

- Agent store: `agent_store_goose_db_version`.
- Queue: `transport_goose_db_version`.
- Server transport: `server_transport_goose_db_version`.
- Server main/auth stores: `goose_db_version` in their respective databases.

When migration sets share a database, apply them sequentially during startup,
before starting workers. Identical migration numbers in different sets are safe
because their version tables are separate. Application tables must not conflict;
dependent sets must be applied in dependency order. This applies both to one
shared `*sql.DB` and to multiple pools opening the same SQLite file.

Provider isolation does not provide cross-provider or cross-process migration
locking. Run only one migration initializer per shared database. Independent
databases may migrate concurrently.

`sqlutil.NewRebinder` validates the dialect once during store initialization and
returns the appropriate sqlx-backed placeholder conversion. Unsupported dialects
are errors, not an implicit SQLite fallback.

## Fresh-install column types

Keep a single shared `migrations/sql` source per store. The migration helper
renders Go text/template actions before Goose parses SQL; do not run these
sources directly through the Goose CLI without rendering them first.

- `id {{uuid "id"}} not null`: SQLite BLOB with `typeof = 'blob'` and
  `length = 16` checks; PostgreSQL native `uuid`.
- `payload {{binary}}`: nullable, variable-length SQLite BLOB or PostgreSQL
  bytea, with no length constraint. Bind raw `[]byte` values; absent content may
  be NULL or an empty binary value depending on the driver.
  Queue `payload` and `result` store raw bytes (AES-GCM ciphertext when enabled),
  without a JSON/base64 wrapper. These schemas target fresh installs only.
- `token_hash {{binary32 "token_hash"}} not null`: SQLite BLOB with storage
  class and 32-byte checks; PostgreSQL `bytea` with `octet_length = 32`.
- `{{uuidLiteral "b8153482-bb50-4b70-81fa-000000000001"}}`: a dialect-correct
  UUID literal for seed rows. The three built-in profile IDs end in 1, 2, 3
  respectively (all, Telegram, Social AI).

The helpers allow SQL NULL; declare `not null` separately for required values,
including primary keys (SQLite otherwise permits NULL in non-integer primary
keys). Optional UUID/hash fields use NULL, never empty strings. Bind UUIDs as
16 bytes on SQLite and native UUID values on PostgreSQL. Bind binary32 values
as exactly 32 bytes, not their hexadecimal or base64 presentation.

Choose constrained types by meaning, not by a name suffix. Internal IDs,
references, message/report IDs, service invocation IDs and run IDs are UUIDs.
SHA-256 token/recovery-code/certificate hashes and raw short-link bearer tokens
are binary32. Hysteria file-set IDs and both config references are also binary32:
they are SHA-256 archive checksums, not UUIDs. Preserve content addressing and
archive integrity verification. `token_encrypted` and other wrapped ciphertext
remain text.
Bcrypt verifiers (`secret_hash`, Hysteria `password_hash`, invite `code_hash`)
remain text, unlike the SHA-256 recovery `code_hash`. Native auth IDs, remote
IDs, composite lock keys, names, and JSON documents remain their existing types.
Audit/event entity references are optional UUIDs; labels belong in their
descriptive fields, not in `entity_id`.

These schemas target fresh installs only. They do not convert existing text-ID
databases. Keep historical CREATE/rebuild definitions type-consistent without
squashing unrelated migrations. A new field must use its domain's constrained
type rather than a broad string type.

Run `GOTOOLCHAIN=go1.25.7 go test ./internal/common/persistence/...` for SQLite,
template validation, constraints, and all five migration sets. To exercise the
same sets on PostgreSQL, point `LAZ_TEST_MIGRATIONS_POSTGRES_URL` at a disposable
test-container database and run `TestFreshPostgresStores`; never use a production
database. The test creates and removes its own isolated schema.
