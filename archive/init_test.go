package archive

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInit(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "Personal archive ?#%")
	if err := os.Mkdir(archivePath, 0700); err != nil { t.Fatal(err) }

	if err := Init(archivePath); err != nil { t.Fatal(err) }

	t.Run("Publishes only the database file", func(t *testing.T) {
		checkArchiveEntries(t, archivePath, []string{databaseFilename})
	})

	// Query the published database, after Init has closed its own connection.
	db, err := openDatabase(filepath.Join(archivePath, databaseFilename), dbOpts{})
	if err != nil { t.Fatal(err) }
	defer db.Close()

	cases := []struct {
		name string
		kind string
		want []string
	}{
		{
			name: "Creates all catalogue tables",
			kind: "table",
			want: []string{
				"archive_files", "fields", "file_tags", "tag_fields",
				"tagged_file_fields", "tags",
			},
		}, {
			name: "Creates the ready files view",
			kind: "view",
			want: []string{"files"},
		}, {
			name: "Creates all catalogue indexes",
			kind: "index",
			want: []string{
				"idx_field_value", "idx_file_sha256", "idx_filename",
				"idx_filesize", "idx_filetype", "idx_pending_archive_files", "idx_tag_name",
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			rows, err := db.Query(`
				SELECT name FROM sqlite_schema
				WHERE type = ? AND sql IS NOT NULL ORDER BY name
			`, test.kind)
			if err != nil { t.Fatal(err) }
			defer rows.Close()
			var names []string
			for rows.Next() {
				var name string
				if err := rows.Scan(&name); err != nil { t.Fatal(err) }
				names = append(names, name)
			}
			// Scan checks each row; Err also catches failures while advancing rows.
			if err := rows.Err(); err != nil { t.Fatal(err) }
			if !slices.Equal(names, test.want) {
				t.Errorf("schema objects %q, expected %q",
					names, test.want)
			}
		})
	}
	t.Run("Enables foreign key enforcement", func(t *testing.T) {
		// Roll back the probe even if a regression allows the invalid assignment.
		tx, err := db.Begin()
		if err != nil { t.Fatal(err) }
		defer tx.Rollback()
		_, err = tx.Exec(
			"INSERT INTO file_tags (file_id, tag_id) VALUES (1, 1)",
		)
		if err == nil {
			t.Error("database accepted a tag assignment without a file or tag")
		}
	})
}

func TestInitRejectsInvalidArchive(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil { t.Fatal(err) }
	cases := []struct {
		name    string
		archive string
		message string
	}{
		{
			name:    "Reject an empty archive path",
			message: "archive path is required",
		}, {
			name:    "Do not create a missing archive",
			archive: filepath.Join(root, "missing"),
			message: "archive must already exist",
		}, {
			name:    "Reject an archive path that is a file",
			archive: file,
			message: "archive path must be a directory",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := Init(test.archive)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("error %v, expected %q", err, test.message)
			}
			checkArchiveEntries(t, root, []string{"file"})
		})
	}
}

func TestInitPreservesExistingDatabase(t *testing.T) {
	archivePath := t.TempDir()
	if err := Init(archivePath); err != nil { t.Fatal(err) }
	path := filepath.Join(archivePath, databaseFilename)
	before, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if err := Init(archivePath); !errors.Is(err, os.ErrExist) {
		t.Fatalf("error %v, expected an existing database error", err)
	}
	after, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if !slices.Equal(before, after) {
		t.Error("initialization modified the existing database")
	}
	checkArchiveEntries(t, archivePath, []string{databaseFilename})
}

func TestInitPreservesExistingPath(t *testing.T) {
	cases := []struct {
		name  string
		setup func(string) error
	}{
		{
			name: "Preserve a non database file",
			setup: func(path string) error {
				return os.WriteFile(path, []byte("existing data"), 0600)
			},
		}, {
			name: "Preserve a directory at the database path",
			setup: func(path string) error {
				return os.Mkdir(path, 0700)
			},
		}, {
			name: "Preserve a dangling symlink at the database path",
			setup: func(path string) error {
				return os.Symlink("missing", path)
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			archivePath := t.TempDir()
			path := filepath.Join(archivePath, databaseFilename)
			if err := test.setup(path); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := Init(archivePath); !errors.Is(err, os.ErrExist) {
				t.Fatalf("error %v, expected an existing path error", err)
			}
			checkSameFile(t, path, before)
			checkArchiveEntries(t, archivePath, []string{databaseFilename})
		})
	}
}

func TestInitCleansUpAfterSchemaFailure(t *testing.T) {
	archivePath := t.TempDir()
	if err := os.WriteFile(filepath.Join(archivePath, "keep"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	err := initializeDatabase(archivePath, `
		CREATE TABLE partial (id INTEGER PRIMARY KEY);
		INVALID SQL;
	`)
	if err == nil || !strings.Contains(err.Error(), "applying database schema") {
		t.Fatalf("error %v, expected a schema error", err)
	}
	checkArchiveEntries(t, archivePath, []string{"keep"})

	// A failed attempt must not prevent subsequent initialization.
	if err := Init(archivePath); err != nil { t.Fatal(err) }
	checkArchiveEntries(t, archivePath, []string{databaseFilename, "keep"})
}

func checkArchiveEntries(t *testing.T, archivePath string, want []string) {
	t.Helper()
	entries, err := os.ReadDir(archivePath)
	if err != nil { t.Fatal(err) }
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, want) {
		t.Errorf("archive entries %q, expected %q", names, want)
	}
}
