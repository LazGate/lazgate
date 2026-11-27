package store

import (
	"database/sql"
	"embed"

	"laz/internal/common/persistence"
	commonmigrations "laz/internal/common/persistence/migrations"
)

const migrationDir = "migrations/sql"

//go:embed migrations/sql/*.sql
var migrationFS embed.FS

func applyMigrations(db *sql.DB, dialect persistence.Dialect) error {
	return commonmigrations.Apply(db, migrationFS, migrationDir, dialect)
}
