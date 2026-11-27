package archive

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoverPendingFiles(t *testing.T) {
	const content = "pending file contents"
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	path := filepath.Join("2000", "01", "02", checksum)
	stagingPath := filepath.Join(filepath.Dir(path), ".staging-interrupted")

	for _, test := range []struct {
		name      string
		staged    string
		published string
		corrupt   string
	}{
		{name: "only staged",       staged: content},
		{name: "only published",                     published: content},
		{name: "both copies",       staged: content, published: content},
		{name: "neither copy"},
		{name: "corrupt staged",    staged: "bad",                     corrupt: stagingPath},
		{name: "corrupt published", staged: content, published: "bad", corrupt: path},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := Init(root); err != nil {
				t.Fatal(err)
			}
			if test.staged != "" {
				createArchivedFile(t, root, stagingPath, test.staged)
			}
			if test.published != "" {
				createArchivedFile(t, root, path, test.published)
			}
			executeSQL(t, root, `
				INSERT INTO archive_files (
					path, filename, mime_type, size_bytes, archival_time, sha256,
					state, staging_path
				) VALUES (?, 'gone.txt', 'text/plain', ?, '2000-01-02T00:00:00Z',
					?, 'pending', ?)
			`, path, len(content), checksum, stagingPath)

			source := makeTestFile(t, content)
			before := snapshotDatabase(t, root)
			warning, err := Recover(root)
			if warning != nil {
				t.Fatalf("unexpected recovery warning: %v", warning)
			}
			if test.corrupt != "" {
				if err == nil || !strings.Contains(err.Error(), test.corrupt) {
					t.Fatalf("expected recovery error for %q, got %v", test.corrupt, err)
				}
				checkDatabaseSnapshot(t, root, before)
				checkFileContents(t, filepath.Join(root, stagingPath), test.staged)
				if test.published != "" {
					checkFileContents(t, filepath.Join(root, path), test.published)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			result, err := Ingest(source.Name(), root, "{}", false)
			if err != nil {
				t.Fatal(err)
			}
			checkFileContents(t, source.Name(), content)
			wantDuplicate := test.staged != "" || test.published != ""
			if result.Duplicate != wantDuplicate || result.Warning != nil {
				t.Fatalf("unexpected ingestion result: %+v", result)
			}
			if wantDuplicate && result.Path != path {
				t.Errorf("recovered path %q, expected %q", result.Path, path)
			}
			checkFileContents(t, filepath.Join(root, result.Path), content)
			if _, err := os.Lstat(filepath.Join(root, stagingPath)); !os.IsNotExist(err) {
				t.Errorf("expected no staging path after recovery, got %v", err)
			}
			db, err := openDatabase(getDBPath(root), dbOpts{})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var ready, pending int
			err = db.QueryRow(`
				SELECT (SELECT COUNT(*) FROM files),
					(SELECT COUNT(*) FROM archive_files WHERE state = 'pending')
			`).Scan(&ready, &pending)
			if err != nil {
				t.Fatal(err)
			}
			if ready != 1 || pending != 0 {
				t.Errorf("expected one ready row and no pending rows, got %d and %d",
					ready, pending)
			}
		})
	}
}
