package archive

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFindDuplicateNoMatch(t *testing.T) {
	t.Run("An empty catalogue needs no hashing", func(t *testing.T) {
		root, tx := makeTestTransaction(t)
		source := makeTestFile(t, "content")
		info, err := source.Stat()
		if err != nil { t.Fatal(err) }
		if _, err := source.Seek(0, io.SeekStart); err != nil { t.Fatal(err) }

		duplicate, checksum, err := findDuplicate(source, info, tx, root)
		if err != nil { t.Fatal(err) }
		if duplicate != nil { t.Errorf("unexpected duplicate: %+v", duplicate) }
		if checksum != "" { t.Errorf("unexpected checksum: %q", checksum) }

		position, err := source.Seek(0, io.SeekCurrent)
		if err != nil { t.Fatal(err) }
		if position != 0 { t.Error("lookup read the source despite an empty catalogue") }
	})

	t.Run("A different recorded size needs no hashing", func(t *testing.T) {
		root, tx := makeTestTransaction(t)
		path := filepath.Join("older", "existing.txt")
		candidate := insertCandidateRecord(t, tx, path, "short")
		createArchivedFile(t, root, candidate.Path, "short")

		source := makeTestFile(t, "long content")
		info, err := source.Stat()
		if err != nil { t.Fatal(err) }
		if _, err := source.Seek(0, io.SeekStart); err != nil { t.Fatal(err) }

		duplicate, checksum, err := findDuplicate(source, info, tx, root)
		if err != nil { t.Fatal(err) }
		if duplicate != nil { t.Errorf("unexpected duplicate: %+v", duplicate) }
		if checksum != "" { t.Errorf("unexpected checksum: %q", checksum) }

		position, err := source.Seek(0, io.SeekCurrent)
		if err != nil { t.Fatal(err) }
		if position != 0 { t.Error("the size filter should leave the source unread") }
	})

	t.Run("Equal size with different contents is not a duplicate", func(t *testing.T) {
		root, tx := makeTestTransaction(t)
		path := filepath.Join("older", "existing.txt")
		candidate := insertCandidateRecord(t, tx, path, "other")
		createArchivedFile(t, root, candidate.Path, "other")

		// Both files contain five bytes, so a checksum is needed to distinguish them.
		source := makeTestFile(t, "input")
		info, err := source.Stat()
		if err != nil { t.Fatal(err) }

		duplicate, checksum, err := findDuplicate(source, info, tx, root)
		if err != nil { t.Fatal(err) }
		if duplicate != nil { t.Errorf("unexpected duplicate: %+v", duplicate) }

		// Preserve the computed source hash for comparison after staging.
		wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte("input")))
		if checksum != wantHash {
			t.Errorf("source checksum %q, expected %q", checksum, wantHash)
		}
	})
}

func TestFindDuplicateMatch(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "Find an identical nonempty file", content: "content"},
		{name: "Find an identical empty file"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root, tx := makeTestTransaction(t)
			path := filepath.Join("older", "existing.txt")
			candidate := insertCandidateRecord(t, tx, path, test.content)
			createArchivedFile(t, root, candidate.Path, test.content)

			source := makeTestFile(t, test.content)
			info, err := source.Stat()
			if err != nil { t.Fatal(err) }

			// The candidate row is uncommitted; lookup must use the supplied tx.
			duplicate, checksum, err := findDuplicate(source, info, tx, root)
			if err != nil { t.Fatal(err) }
			if duplicate == nil { t.Fatal("expected an existing file record") }
			if *duplicate != candidate {
				t.Errorf("duplicate %+v, expected %+v", *duplicate, candidate)
			}
			wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(test.content)))
			if checksum != wantHash {
				t.Errorf("source checksum %q, expected %q", checksum, wantHash)
			}

			// Lookup must leave the source open and the caller's transaction active.
			if _, err := source.Stat(); err != nil { t.Fatal(err) }
			var count int
			err = tx.QueryRow("SELECT COUNT(*) FROM files").Scan(&count)
			if err != nil { t.Fatal(err) }
			if count != 1 { t.Errorf("file count %d, expected 1", count) }
		})
	}
}

func TestFindDuplicateInvalidCandidate(t *testing.T) {
	t.Run("A matching record with a missing file is an error", func(t *testing.T) {
		root, tx := makeTestTransaction(t)
		path := filepath.Join("older", "missing.txt")
		insertCandidateRecord(t, tx, path, "content")
		// Deliberately leave the recorded archive path absent.

		source := makeTestFile(t, "content")
		info, err := source.Stat()
		if err != nil { t.Fatal(err) }

		duplicate, checksum, err := findDuplicate(source, info, tx, root)
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("error %v, expected a missing archived file", err)
		}
		if duplicate != nil || checksum != "" {
			t.Error("failed lookup must not return a usable duplicate or checksum")
		}
	})

	t.Run("A directory at the recorded file path is an error", func(t *testing.T) {
		root, tx := makeTestTransaction(t)
		path := filepath.Join("older", "directory")
		candidate := insertCandidateRecord(t, tx, path, "content")
		if err := os.MkdirAll(filepath.Join(root, candidate.Path), 0700); err != nil {
			t.Fatal(err)
		}

		source := makeTestFile(t, "content")
		info, err := source.Stat()
		if err != nil { t.Fatal(err) }

		duplicate, checksum, err := findDuplicate(source, info, tx, root)
		if err == nil || !strings.Contains(err.Error(), "regular file") {
			t.Fatalf("error %v, expected rejection of a nonregular candidate", err)
		}
		if duplicate != nil || checksum != "" {
			t.Error("failed lookup must not return a usable duplicate or checksum")
		}
	})

	t.Run("A matching recorded hash does not excuse corrupted bytes", func(t *testing.T) {
		root, tx := makeTestTransaction(t)
		path := filepath.Join("older", "corrupted.txt")
		candidate := insertCandidateRecord(t, tx, path, "original")
		// The DB describes original bytes; the archived file now contains other bytes.
		createArchivedFile(t, root, candidate.Path, "corrupt!")

		source := makeTestFile(t, "original")
		info, err := source.Stat()
		if err != nil { t.Fatal(err) }

		duplicate, checksum, err := findDuplicate(source, info, tx, root)
		if err == nil || !strings.Contains(err.Error(), "differs in content") {
			t.Fatalf("error %v, expected a content mismatch", err)
		}
		if duplicate != nil || checksum != "" {
			t.Error("failed lookup must not return a usable duplicate or checksum")
		}
	})
}

func TestFindDuplicateChangedSource(t *testing.T) {
	root, tx := makeTestTransaction(t)
	path := filepath.Join("older", "existing.txt")
	candidate := insertCandidateRecord(t, tx, path, "content")
	createArchivedFile(t, root, candidate.Path, "content")

	source := makeTestFile(t, "content")
	info, err := source.Stat()
	if err != nil { t.Fatal(err) }
	// Change only the timestamp after validation; the contents still match.
	stamp := time.Unix(100, 0)
	if err := os.Chtimes(source.Name(), stamp, stamp); err != nil { t.Fatal(err) }

	duplicate, checksum, err := findDuplicate(source, info, tx, root)
	wantError := fmt.Sprintf(fileChangedMessage, source.Name())
	if err == nil || err.Error() != wantError {
		t.Fatalf("error %v, expected %q", err, wantError)
	}
	if duplicate != nil || checksum != "" {
		t.Error("changed source must not produce a usable result")
	}
}

func TestFindDuplicateTransactionError(t *testing.T) {
	root, tx := makeTestTransaction(t)
	source := makeTestFile(t, "content")
	info, err := source.Stat()
	if err != nil { t.Fatal(err) }
	if err := tx.Rollback(); err != nil { t.Fatal(err) }

	duplicate, checksum, err := findDuplicate(source, info, tx, root)
	if !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("error %v, expected the transaction error to be preserved", err)
	}
	if duplicate != nil || checksum != "" {
		t.Error("failed query must not produce a usable result")
	}
}

// insertCandidateRecord changes only the DB; it does not create an archived file.
// content supplies the size and checksum represented by that record.
func insertCandidateRecord(
	t *testing.T, tx *sql.Tx, path, content string,
) duplicateFile {
	t.Helper()
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	result, err := tx.Exec(`
		INSERT INTO files (
			path, filename, mime_type, size_bytes, archival_time, sha256
		) VALUES (?, ?, ?, ?, ?, ?)
	`, path, filepath.Base(path), "text/plain", len(content),
		"2024-01-01T00:00:00Z", checksum)
	if err != nil { t.Fatal(err) }
	id, err := result.LastInsertId()
	if err != nil { t.Fatal(err) }
	return duplicateFile{ID: id, Path: path}
}

func createArchivedFile(t *testing.T, root, path, content string) {
	t.Helper()
	absolute := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(absolute, []byte(content), 0600); err != nil { t.Fatal(err) }
}

func makeTestTransaction(t *testing.T) (string, *sql.Tx) {
	t.Helper()
	root := t.TempDir()
	if err := Init(root); err != nil { t.Fatal(err) }
	db, err := openDatabase(getDBPath(root), dbOpts{immediateTransactions: true})
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { db.Close() })
	tx, err := db.Begin()
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { tx.Rollback() })
	return root, tx
}
