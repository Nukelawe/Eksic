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
// An existing database is never replaced. Success produces no output.
func Init(archivePath string) (string, error) {
	return "", initializeDatabase(archivePath, databaseSchema)
}

func initializeDatabase(archivePath, schema string) error {
	archivePath, err := archiveDirectory(archivePath)
	if err != nil {
		return err
	}

	destination := filepath.Join(archivePath, databaseFilename)
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("database already exists: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check database path: %w", err)
	}

	// Build the database privately before publishing it at its final path.
	temporary, err := os.CreateTemp(archivePath, ".catalogue-init-*")
	if err != nil {
		return fmt.Errorf("create temporary database: %w", err)
	}
	defer os.Remove(temporary.Name())
	if err := temporary.Close(); err != nil {
		return err
	}

	db, err := openDatabase(temporary.Name())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin database initialization: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schema); err != nil {
		return fmt.Errorf("apply database schema: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit database initialization: %w", err)
	}
	if err := db.Close(); err != nil {
		return fmt.Errorf("close database: %w", err)
	}

	// Unlike Rename, Link refuses to replace a concurrently created database.
	if err := os.Link(temporary.Name(), destination); err != nil {
		return fmt.Errorf("publish database: %w", err)
	}
	return nil
}

// openDatabase opens an existing file and enables foreign keys on every connection.
// URI escaping keeps archive names containing '?' or '#' from becoming options.
func openDatabase(path string) (*sql.DB, error) {
	uri := url.URL{
		Scheme: "file", Path: path,
		RawQuery: "mode=rw&_foreign_keys=on",
	}
	return sql.Open("sqlite3", uri.String())
}
