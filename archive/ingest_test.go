package archive

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestIngestNewFile(t *testing.T) {
	const content = "example content\n"
	root := t.TempDir()
	if err := Init(root); err != nil { t.Fatal(err) }
	source := makeTestFile(t, content)

	// Ingest once; each subtest checks a different aspect of the same result.
	before := time.Now().UTC()
	output, err := Ingest(source.Name(), root, "{}", false)
	after := time.Now().UTC()
	if err != nil { t.Fatal(err) }

	var returned fileMetadata
	if err := json.Unmarshal([]byte(output), &returned); err != nil { t.Fatal(err) }
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	directory := filepath.FromSlash(returned.ArchivalTime.UTC().Format("2006/01/02"))

	t.Run("Returns source and storage metadata", func(t *testing.T) {
		wantFilename := filepath.Base(source.Name())
		if returned.Filename != wantFilename {
			t.Errorf("filename %q, expected %q", returned.Filename, wantFilename)
		}
		if returned.MimeType != "text/plain" {
			t.Errorf("MIME type %q, expected text/plain", returned.MimeType)
		}
		if returned.SizeBytes != int64(len(content)) || returned.Sha256 != checksum {
			t.Errorf("unexpected content metadata: %+v", returned)
		}
		if returned.ArchivalTime.Before(before) || returned.ArchivalTime.After(after) {
			t.Errorf("archival time %v is outside ingestion", returned.ArchivalTime)
		}
		if returned.Path != filepath.Join(directory, checksum) {
			t.Errorf("unexpected archived path %q", returned.Path)
		}
	})

	t.Run("Publishes the original file contents", func(t *testing.T) {
		contents, err := os.ReadFile(filepath.Join(root, returned.Path))
		if err != nil { t.Fatal(err) }
		if string(contents) != content { t.Error("archived content differs") }
	})

	t.Run("Leaves no staged copy in the storage directory", func(t *testing.T) {
		checkArchiveEntries(t, filepath.Join(root, directory), []string{checksum})
	})

	t.Run("Stores the returned metadata in the database", func(t *testing.T) {
		db, err := openDatabase(getDBPath(root), dbOpts{})
		if err != nil { t.Fatal(err) }
		defer db.Close()
		var stored fileMetadata
		var timestamp string
		err = db.QueryRow(`
			SELECT path, filename, mime_type, size_bytes, archival_time, sha256
			FROM files
		`).Scan(&stored.Path, &stored.Filename, &stored.MimeType, &stored.SizeBytes,
			&timestamp, &stored.Sha256)
		if err != nil { t.Fatal(err) }
		stored.ArchivalTime, err = time.Parse(time.RFC3339Nano, timestamp)
		if err != nil { t.Fatal(err) }
		if stored != returned {
			t.Errorf("stored metadata %+v, expected %+v", stored, returned)
		}
	})
}

func TestIngestDuplicateFromEarlierDate(t *testing.T) {
	const content = "example content\n"
	root, tx := makeTestTransaction(t)
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	original := fileMetadata{
		Filename:     "original.txt",
		Path:         filepath.Join("2000", "01", "02", checksum),
		ArchivalTime: time.Date(2000, time.January, 2, 0, 0, 0, 0, time.UTC),
		MimeType:     "text/plain",
		SizeBytes:    int64(len(content)),
		Sha256:       checksum,
	}
	// Seed an older ingestion without depending on today's storage directory.
	createArchivedFile(t, root, original.Path, content)
	if err := saveMetadata(original, tx); err != nil { t.Fatal(err) }
	if err := tx.Commit(); err != nil { t.Fatal(err) }
	archivedPath := filepath.Join(root, original.Path)
	// Keep the original file open so its identity survives any attempted replacement.
	archived, err := os.Open(archivedPath)
	if err != nil { t.Fatal(err) }
	defer archived.Close()
	originalInfo, err := archived.Stat()
	if err != nil { t.Fatal(err) }
	source := makeTestFile(t, content)
	before := archiveTree(t, root)

	// Ingest once; all checks below observe the same duplicate lookup.
	output, err := Ingest(source.Name(), root, "{}", false)
	if err != nil { t.Fatal(err) }

	t.Run("Reports the existing archived path", func(t *testing.T) {
		wantOutput := fmt.Sprintf("already archived: %q", original.Path)
		if output != wantOutput { t.Errorf("output %q, expected %q", output, wantOutput) }
	})

	t.Run("Leaves no additional files or directories", func(t *testing.T) {
		after := archiveTree(t, root)
		if !slices.Equal(before, after) {
			t.Errorf("archive entries %q, expected %q", after, before)
		}
	})

	t.Run("Preserves the archived file identity", func(t *testing.T) {
		currentInfo, err := os.Stat(archivedPath)
		if err != nil { t.Fatal(err) }
		if !os.SameFile(originalInfo, currentInfo) {
			t.Error("duplicate ingestion replaced the existing archived file")
		}
	})

	t.Run("Preserves the archived file contents", func(t *testing.T) {
		contents, err := os.ReadFile(archivedPath)
		if err != nil { t.Fatal(err) }
		if string(contents) != content { t.Error("archived contents changed") }
	})

	t.Run("Preserves the database record and its archival time", func(t *testing.T) {
		db, err := openDatabase(getDBPath(root), dbOpts{})
		if err != nil { t.Fatal(err) }
		defer db.Close()
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM files").Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 { t.Errorf("file count %d, expected 1", count) }
		var storedPath, storedTime string
		err = db.QueryRow(`
			SELECT path, archival_time FROM files
		`).Scan(&storedPath, &storedTime)
		if err != nil { t.Fatal(err) }
		if storedPath != original.Path {
			t.Errorf("stored path %q, expected %q", storedPath, original.Path)
		}
		wantTime := original.ArchivalTime.Format(time.RFC3339Nano)
		if storedTime != wantTime {
			t.Errorf("archival time %q, expected %q", storedTime, wantTime)
		}
	})
}

func TestIngestRejectsInvalidSource(t *testing.T) {
	t.Run("Reject a missing source file", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "missing")

		_, err := Ingest(source, root, "{}", false)
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("error %v, expected a missing source error", err)
		}
		checkArchiveEntries(t, root, nil)
	})

	t.Run("Reject a directory as the source", func(t *testing.T) {
		root := t.TempDir()

		_, err := Ingest(root, root, "{}", false)
		if err == nil || !strings.Contains(err.Error(), "must be a regular file") {
			t.Fatalf("error %v, expected rejection of a nonregular source", err)
		}
		checkArchiveEntries(t, root, nil)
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
		checkArchiveEntries(t, root, nil)
	})

	t.Run("Reject a file as the archive directory", func(t *testing.T) {
		source := makeTestFile(t, "content")

		_, err := Ingest(source.Name(), source.Name(), "{}", false)
		if err == nil || err.Error() != "archive path must be a directory" {
			t.Fatalf("error %v, expected rejection of a non-directory archive", err)
		}
	})
}
