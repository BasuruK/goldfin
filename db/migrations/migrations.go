package migrations

import (
	"database/sql"
	"embed"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed *.sql
var FS embed.FS

// NewProvider serializes migrations across processes using a Postgres session lock.
// Create a fresh provider when retrying failed startup; goose caches initialization.
func NewProvider(db *sql.DB) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, err
	}
	return goose.NewProvider(goose.DialectPostgres, db, FS, goose.WithSessionLocker(locker))
}

// NewSchemaProvider migrates one schema without the cross-process session lock. A test owns a
// disposable schema of its own, so the lock protects nothing there: it is database-wide, and
// parallel test packages would fail to acquire it instead of migrating their own schema.
func NewSchemaProvider(db *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectPostgres, db, FS)
}
