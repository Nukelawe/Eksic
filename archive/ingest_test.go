package archive

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
)

func TestIngestNewFile(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	const content = "example content\n"
	source := makeTestFile(t, content)

	// Ingest once; each subtest checks a different aspect of the same result.
	beforeTime := time.Now().UTC()
	result, err := Ingest(source.Name(), root, "{}", false)
	afterTime := time.Now().UTC()
	if err != nil { t.Fatal(err) }

	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	directory := filepath.Dir(result.Path)

	t.Run("Returns the archived path as a new ingestion", func(t *testing.T) {
		if result.Duplicate || result.Recovered {
			t.Errorf("unexpected result for new content: %+v", result)
		}
		if filepath.IsAbs(result.Path) {
			t.Errorf("archived path %q must be relative to the archive root", result.Path)
		}
		if filepath.Base(result.Path) != checksum {
			t.Errorf("archived path %q does not use the source checksum", result.Path)
		}
	})

	t.Run("Publishes the original file contents", func(t *testing.T) {
		publishedContent, err := os.ReadFile(filepath.Join(root, result.Path))
		if err != nil {
			t.Fatal(err)
		}
		if string(publishedContent) != content {
			t.Error("archived content differs")
		}
	})

	checkArchiveEntries(t, filepath.Join(root, directory), []string{checksum})

	t.Run("Stores file metadata in the database", func(t *testing.T) {
		db, err := openDatabase(getDBPath(root), dbOpts{})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var stored fileMetadata
		var timestamp string
		err = db.QueryRow(`
			SELECT path, filename, mime_type, size_bytes, archival_time, sha256
			FROM files
		`).Scan(&stored.Path, &stored.Filename, &stored.MimeType, &stored.SizeBytes,
			&timestamp, &stored.Sha256)
		if err != nil {
			t.Fatal(err)
		}
		stored.ArchivalTime, err = time.Parse(time.RFC3339Nano, timestamp)
		if err != nil {
			t.Fatal(err)
		}

		wantFilename := filepath.Base(source.Name())
		if stored.Filename != wantFilename {
			t.Errorf("filename %q, expected %q", stored.Filename, wantFilename)
		}
		if stored.MimeType != "text/plain" {
			t.Errorf("MIME type %q, expected text/plain", stored.MimeType)
		}
		if stored.SizeBytes != int64(len(content)) || stored.Sha256 != checksum {
			t.Errorf("unexpected content metadata: %+v", stored)
		}
		if stored.ArchivalTime.Before(beforeTime) || stored.ArchivalTime.After(afterTime) {
			t.Errorf("archival time %v is outside ingestion", stored.ArchivalTime)
		}
		if stored.Path != result.Path {
			t.Errorf("stored path %q, expected returned path %q", stored.Path, result.Path)
		}
		date := filepath.FromSlash(stored.ArchivalTime.UTC().Format("2006/01/02"))
		if stored.Path != filepath.Join(date, checksum) {
			t.Errorf("stored path %q does not match archival time and checksum", stored.Path)
		}
	})
}

func TestIngestDuplicateFromEarlierDate(t *testing.T) {
	const content = "example content\n"
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	originalPath := filepath.Join("2000", "01", "02", checksum)
	// Seed an older ingestion without depending on today's storage directory.
	createArchivedFile(t, root, originalPath, content)
	executeSQL(t, root, `
		INSERT INTO archive_files (
			path, filename, mime_type, size_bytes, archival_time, sha256, state
		) VALUES (?, 'original.txt', 'text/plain', ?, '2000-01-02T00:00:00Z', ?, 'ready')
	`, originalPath, len(content), checksum)
	archivedPath := filepath.Join(root, originalPath)
	// Keep the original file open so its identity survives any attempted replacement.
	archived, err := os.Open(archivedPath)
	if err != nil {
		t.Fatal(err)
	}
	defer archived.Close()
	originalInfo, err := archived.Stat()
	if err != nil {
		t.Fatal(err)
	}
	source := makeTestFile(t, content)
	beforeFiles := archiveTree(t, root)
	beforeDatabase := snapshotDatabase(t, root)

	result, err := Ingest(source.Name(), root, "{}", false)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("Reports reuse of the existing archived path", func(t *testing.T) {
		want := IngestResult{Path: originalPath, Duplicate: true}
		if result != want { t.Errorf("result %+v, expected %+v", result, want) }
	})

	checkSameFile(t, archivedPath, originalInfo)
	checkArchiveTree(t, root, beforeFiles)
	checkFileContents(t, archivedPath, content)
	checkDatabaseSnapshot(t, root, beforeDatabase)
}

func TestIngestReusesPublishedFileWithoutRecord(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	const content = "example content\n"
	source := makeTestFile(t, content)
	original, err := Ingest(source.Name(), root, "{}", false)
	if err != nil {
		t.Fatal(err)
	}
	archivedPath := filepath.Join(root, original.Path)
	// Hold the file open so the OS cannot reuse its inode during the retry.
	archived, originalInfo, err := openRegularFile(archivedPath)
	if err != nil {
		t.Fatal(err)
	}
	defer archived.Close()
	beforeFiles := archiveTree(t, root)

	executeSQL(t, root, "DELETE FROM archive_files")

	beforeRetry := time.Now().UTC()
	retry, err := Ingest(source.Name(), root, "{}", false)
	afterRetry := time.Now().UTC()
	if err != nil {
		t.Fatal(err)
	}
	want := IngestResult{Path: original.Path, Duplicate: true, Recovered: true}
	if retry != want {
		t.Errorf("retry result %+v, expected %+v", retry, want)
	}
	checkSameFile(t, archivedPath, originalInfo)
	checkArchiveTree(t, root, beforeFiles)
	checkFileContents(t, archivedPath, content)

	db, err := openDatabase(getDBPath(root), dbOpts{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	var stored fileMetadata
	var timestamp string
	err = db.QueryRow(`
		SELECT COUNT(*) OVER (), path, filename, mime_type, size_bytes, archival_time, sha256
		FROM files
	`).Scan(&count, &stored.Path, &stored.Filename, &stored.MimeType, &stored.SizeBytes,
		&timestamp, &stored.Sha256)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("expected one restored row, got %d", count)
	}
	wantMetadata := fileMetadata{
		Path:      original.Path,
		Filename:  filepath.Base(source.Name()),
		MimeType:  "text/plain",
		SizeBytes: int64(len(content)),
		Sha256:    fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
	}
	if stored != wantMetadata {
		t.Errorf("restored metadata %+v, expected %+v", stored, wantMetadata)
	}
	archivalTime, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		t.Fatal(err)
	}
	if archivalTime.Before(beforeRetry) || archivalTime.After(afterRetry) {
		t.Errorf("archival time %v is outside the retry", archivalTime)
	}
}

func TestIngestPreservesPublishedFileOnRecoveryFailure(t *testing.T) {
	const content = "example content\n"
	for _, test := range []struct {
		name           string
		publishedBytes string
		failCommit     bool
	}{
		{name: "conflicting bytes", publishedBytes: "example conflict"},
		{name: "failed commit", publishedBytes: content, failCommit: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := Init(root); err != nil {
				t.Fatal(err)
			}
			source := makeTestFile(t, content)
			original, err := Ingest(source.Name(), root, "{}", false)
			if err != nil {
				t.Fatal(err)
			}
			executeSQL(t, root, "DELETE FROM archive_files")
			if test.failCommit {
				executeSQL(t, root, failIngestCommitSQL)
			}
			publishedPath := filepath.Join(root, original.Path)
			if err := os.WriteFile(
				publishedPath, []byte(test.publishedBytes), 0600,
			); err != nil {
				t.Fatal(err)
			}
			archived, info, err := openRegularFile(publishedPath)
			if err != nil {
				t.Fatal(err)
			}
			defer archived.Close()
			beforeFiles := archiveTree(t, root)
			beforeDatabase := snapshotDatabase(t, root)

			result, err := Ingest(source.Name(), root, "{}", false)
			if test.failCommit {
				var sqliteErr sqlite3.Error
				if !errors.As(err, &sqliteErr) ||
					sqliteErr.ExtendedCode != sqlite3.ErrConstraintForeignKey ||
					!strings.Contains(err.Error(), "committing transaction") {
					t.Errorf("unexpected ingest error: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), publishedPath) ||
				!strings.Contains(err.Error(), "differs in content") {
				t.Errorf("unexpected ingest error: %v", err)
			}
			if result != (IngestResult{}) {
				t.Errorf("expected zero result, got %+v", result)
			}
			checkSameFile(t, publishedPath, info)
			checkFileContents(t, publishedPath, test.publishedBytes)
			if test.failCommit {
				checkArchiveTree(t, root, beforeFiles)
				checkDatabaseSnapshot(t, root, beforeDatabase)
			} else {
				checkPendingIngest(t, root, original.Path, content)
			}
		})
	}
}

func TestIngestPreservesPendingRecordWhenReadyUpdateFails(t *testing.T) {
	const content = "example content\n"
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	executeSQL(t, root, `
		CREATE TRIGGER fail_ready_update
		BEFORE UPDATE OF state ON archive_files
		WHEN NEW.state = 'ready'
		BEGIN
			SELECT RAISE(ABORT, 'ready update failed');
		END;
	`)
	source := makeTestFile(t, content)
	result, err := Ingest(source.Name(), root, "{}", false)
	if err == nil || !strings.Contains(err.Error(), "marking archived file ready") {
		t.Fatalf("unexpected ingest error: %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}

	path := checkPendingIngest(t, root, "", content)
	checkFileContents(t, filepath.Join(root, path), content)
	checkFileContents(t, source.Name(), content)
}

func TestIngestRejectsMetadataInsert(t *testing.T) {
	const content = "example content\n"
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	executeSQL(t, root, `
		CREATE TRIGGER fail_metadata_insert
		BEFORE INSERT ON archive_files
		BEGIN
			SELECT RAISE(ABORT, 'metadata insertion failed');
		END;
	`)
	source := makeTestFile(t, content)
	beforeFiles := archiveTree(t, root)
	beforeDatabase := snapshotDatabase(t, root)

	result, err := Ingest(source.Name(), root, "{}", false)
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) ||
		sqliteErr.ExtendedCode != sqlite3.ErrConstraintTrigger ||
		!strings.Contains(err.Error(), "inserting pending file metadata") {
		t.Errorf("unexpected ingest error: %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}
	checkArchiveTree(t, root, beforeFiles)
	checkDatabaseSnapshot(t, root, beforeDatabase)
	checkFileContents(t, source.Name(), content)
}

const failIngestCommitSQL = `
		CREATE TABLE commit_failure (
			file_id INTEGER REFERENCES archive_files(id)
				DEFERRABLE INITIALLY DEFERRED
		);
		CREATE TRIGGER fail_ingest_commit
		AFTER INSERT ON archive_files
		BEGIN
			INSERT INTO commit_failure (file_id) VALUES (-1);
		END;
	`

func TestIngestRollsBackOnCommitFailure(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	executeSQL(t, root, failIngestCommitSQL)
	const content = "example content\n"
	source := makeTestFile(t, content)
	beforeFiles := archiveTree(t, root)
	beforeDatabase := snapshotDatabase(t, root)

	result, err := Ingest(source.Name(), root, "{}", false)
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) ||
		sqliteErr.ExtendedCode != sqlite3.ErrConstraintForeignKey ||
		!strings.Contains(err.Error(), "committing transaction") {
		t.Errorf("unexpected ingest error: %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}
	checkArchiveTree(t, root, beforeFiles)
	checkDatabaseSnapshot(t, root, beforeDatabase)
	checkFileContents(t, source.Name(), content)
}

func TestIngestPreservesPendingRecordWhenReadyCommitFails(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	executeSQL(t, root, `
		CREATE TABLE ready_commit_failure (
			file_id INTEGER NOT NULL REFERENCES archive_files(id)
				DEFERRABLE INITIALLY DEFERRED
		);
		CREATE TRIGGER fail_ready_commit
		AFTER UPDATE OF state ON archive_files
		WHEN OLD.state = 'pending' AND NEW.state = 'ready'
		BEGIN
			INSERT INTO ready_commit_failure (file_id) VALUES (-1);
		END;
	`)
	const content = "example content\n"
	source := makeTestFile(t, content)

	result, err := Ingest(source.Name(), root, "{}", false)
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) ||
		sqliteErr.ExtendedCode != sqlite3.ErrConstraintForeignKey ||
		!strings.Contains(err.Error(), "marking archived file ready") {
		t.Fatalf("unexpected ingest error: %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}

	path := checkPendingIngest(t, root, "", content)
	checkFileContents(t, filepath.Join(root, path), content)
	checkFileContents(t, source.Name(), content)
}

func TestIngestRejectsInvalidDatabase(t *testing.T) {
	root := t.TempDir()
	const invalidDatabase = "not a DB"
	if err := os.WriteFile(getDBPath(root), []byte(invalidDatabase), 0600); err != nil {
		t.Fatal(err)
	}
	const content = "example content\n"
	source := makeTestFile(t, content)
	beforeFiles := archiveTree(t, root)

	result, err := Ingest(source.Name(), root, "{}", false)
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code != sqlite3.ErrNotADB {
		t.Errorf("expected SQLITE_NOTADB, got %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}
	checkArchiveTree(t, root, beforeFiles)
	checkFileContents(t, getDBPath(root), invalidDatabase)
	checkFileContents(t, source.Name(), content)
}

func TestIngestRejectsReadonlyDatabase(t *testing.T) {
	root := t.TempDir()
	if err := Init(root); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(getDBPath(root), 0400); err != nil {
		t.Fatal(err)
	}
	const content = "example content\n"
	beforeDatabase := snapshotDatabase(t, root)
	source := makeTestFile(t, content)
	beforeFiles := archiveTree(t, root)

	result, err := Ingest(source.Name(), root, "{}", false)
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code != sqlite3.ErrReadonly {
		t.Errorf("expected SQLITE_READONLY, got %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}
	checkArchiveTree(t, root, beforeFiles)
	checkDatabaseSnapshot(t, root, beforeDatabase)
	checkFileContents(t, source.Name(), content)
}

func TestIngestDatabaseBusyFailure(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the SQLite busy timeout")
	}
	root, tx := makeTestTransaction(t)
	const content = "example content\n"
	source := makeTestFile(t, content)
	beforeFiles := archiveTree(t, root)

	result, err := Ingest(source.Name(), root, "{}", false)
	var sqliteErr sqlite3.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code != sqlite3.ErrBusy ||
		!strings.Contains(err.Error(), "starting ingestion transaction") {
		t.Errorf("expected SQLITE_BUSY, got %v", err)
	}
	if result != (IngestResult{}) {
		t.Errorf("expected zero result, got %+v", result)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	checkArchiveTree(t, root, beforeFiles)
	checkFileContents(t, source.Name(), content)
}

func TestIngestRejectsInvalidSource(t *testing.T) {
	t.Run("Reject a missing source file", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "missing")

		_, err := Ingest(source, root, "{}", false)
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("error %v, expected a missing source error", err)
		}
		checkArchiveEntries(t, root, []string{})
	})

	t.Run("Reject a directory as the source", func(t *testing.T) {
		root := t.TempDir()

		_, err := Ingest(root, root, "{}", false)
		if err == nil || !strings.Contains(err.Error(), "must be a regular file") {
			t.Fatalf("error %v, expected rejection of a nonregular source", err)
		}
		checkArchiveEntries(t, root, []string{})
	})
}

func TestIngestRejectsInvalidArchive(t *testing.T) {
	t.Run("Reject an empty archive path", func(t *testing.T) {
		source := makeTestFile(t, "content")

		_, err := Ingest(source.Name(), "", "{}", false)
		if err == nil || err.Error() != "archive path is required" {
			t.Fatalf("error %v, expected an empty archive path error", err)
		}
	})

	t.Run("Do not create a missing archive directory", func(t *testing.T) {
		root := t.TempDir()
		archivePath := filepath.Join(root, "missing")
		source := makeTestFile(t, "content")

		_, err := Ingest(source.Name(), archivePath, "{}", false)
		if !errors.Is(err, os.ErrNotExist) ||
			!strings.Contains(err.Error(), "archive must already exist") {
			t.Fatalf("error %v, expected a missing archive error", err)
		}
		checkArchiveEntries(t, root, []string{})
	})

	t.Run("Reject a file as the archive directory", func(t *testing.T) {
		source := makeTestFile(t, "content")

		_, err := Ingest(source.Name(), source.Name(), "{}", false)
		if err == nil || err.Error() != "archive path must be a directory" {
			t.Fatalf("error %v, expected rejection of a non-directory archive", err)
		}
	})
}

func checkDatabaseSnapshot(t *testing.T, archivePath, want string) {
	t.Helper()
	if got := snapshotDatabase(t, archivePath); got != want {
		t.Errorf("database changed:\nbefore:\n%safter:\n%s", want, got)
	}
}

func checkArchiveTree(t *testing.T, root string, want []string) {
	t.Helper()
	if got := archiveTree(t, root); !slices.Equal(got, want) {
		t.Errorf("archive entries %q, expected %q", got, want)
	}
}

func checkSameFile(t *testing.T, path string, before os.FileInfo) {
	t.Helper()
	after, err := os.Lstat(path)
	if err != nil {
		t.Errorf("checking file identity at %q: %v", path, err)
		return
	}
	if !os.SameFile(before, after) {
		t.Errorf("filesystem entry at %q was replaced", path)
	}
}

func checkPendingIngest(t *testing.T, root, wantPath, content string) string {
	t.Helper()
	db, err := openDatabase(getDBPath(root), dbOpts{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var path, stagingPath string
	err = db.QueryRow(`
		SELECT path, staging_path FROM archive_files WHERE state = 'pending'
	`).Scan(&path, &stagingPath)
	if err != nil {
		t.Fatal(err)
	}
	if wantPath != "" && path != wantPath {
		t.Errorf("pending path %q, expected %q", path, wantPath)
	}
	if !filepath.IsLocal(stagingPath) {
		t.Fatalf("expected archive-relative staging path, got %q", stagingPath)
	}
	checkFileContents(t, filepath.Join(root, stagingPath), content)

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM files").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("expected no ready rows, got %d", count)
	}
	return path
}

func checkFileContents(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
		return
	}
	if string(got) != want {
		t.Errorf("contents of %q = %q, expected %q", path, got, want)
	}
}
