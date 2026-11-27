package archive

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

const databaseFilename = "catalogue.sqlite3"

//go:embed schema.sql
var databaseSchema string

// Init creates a catalogue database in an existing archive directory.
// An existing database is never replaced.
func Init(archivePath string) error {
	return initializeDatabase(archivePath, databaseSchema)
}

func getDBPath(archivePath string) string {
	return filepath.Join(archivePath, databaseFilename)
}

func initializeDatabase(archivePath, schema string) error {
	archivePath, err := archiveDirectory(archivePath)
	if err != nil { return err }

	destination := getDBPath(archivePath)
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("database already exists: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking database path: %w", err)
	}

	// Build the database privately before publishing it at its final path.
	temporary, err := os.CreateTemp(archivePath, ".catalogue-init-*")
	if err != nil {
		return fmt.Errorf("creating temporary database: %w", err)
	}
	defer os.Remove(temporary.Name())
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("closing temporary database file: %w", err)
	}

	db, err := openDatabase(temporary.Name(), dbOpts{})
	if err != nil {
		return fmt.Errorf("opening temporary database: %w", err)
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("starting database initialization transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schema); err != nil {
		return fmt.Errorf("applying database schema: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing database initialization: %w", err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("closing temporary database: %w", err)
	}

	// Unlike Rename, Link refuses to replace a concurrently created database.
	if err := os.Link(temporary.Name(), destination); err != nil {
		return fmt.Errorf("publishing database: %w", err)
	}
	return nil
}

type dbOpts struct {
	readOnly              bool
	immediateTransactions bool
}

// openDatabase configures SQLite connections for an existing database file.
// Foreign keys are enabled on every connection; opening is deferred until first use.
// URI escaping keeps archive names containing '?' or '#' from becoming options.
func openDatabase(path string, options dbOpts) (*sql.DB, error) {
	if err := rejectArchiveSymlink(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	query := url.Values{}
	if options.readOnly {
		query.Set("mode", "ro")
	} else {
		query.Set("mode", "rw")
	}
	query.Set("_foreign_keys", "on")
	// In DELETE journal mode, sync the database directory after removing the journal.
	query.Set("_synchronous", "EXTRA")
	if options.immediateTransactions {
		query.Set("_txlock", "immediate")
	}
	uri := url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: query.Encode(),
	}
	return sql.Open("sqlite3", uri.String())
}
