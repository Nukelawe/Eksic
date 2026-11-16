package archive

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "original.txt")
	content := []byte("A catalogue example.\n")
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(root, "archive")
	if err := os.Mkdir(archivePath, 0755); err != nil {
		t.Fatal(err)
	}
	first, err := storeFile(source, archivePath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := storeFile(source, archivePath)
	if err != nil {
		t.Fatal(err)
	}

	if first.Filename != "original.txt" ||
		first.SizeBytes != int64(len(content)) ||
		first.MIMEType != "text/plain" ||
		first.SHA256 != fmt.Sprintf("%x", sha256.Sum256(content)) {
		t.Fatalf("unexpected metadata: %+v", first)
	}
	if first.ArchivedPath != second.ArchivedPath {
		t.Fatal("duplicate was not reused")
	}
	for _, path := range []string{source, first.ArchivedPath} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != string(content) {
			t.Fatalf("content mismatch at %s: %v", path, err)
		}
	}
	if err := os.WriteFile(first.ArchivedPath, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := storeFile(source, archivePath); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected corruption error, got %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(first.ArchivedPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("temporary files remain: %v", entries)
	}
}

func TestEmptyAndMissing(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "empty")
	if err := os.WriteFile(source, nil, 0600); err != nil {
		t.Fatal(err)
	}
	result, err := storeFile(source, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if result.SizeBytes != 0 || result.SHA256 != fmt.Sprintf("%x", sha256.Sum256(nil)) {
		t.Fatal("expected empty target file")
	}
	if _, err := storeFile(filepath.Join(root, "missing"), root); err == nil {
		t.Fatal("expected missing source error")
	}
	if _, err := storeFile(root, root); err == nil {
		t.Fatal("expected directory error")
	}
}

func TestArchiveConfiguration(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.txt")
	if err := os.WriteFile(source, []byte("lorem ipsum\n"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err := storeFile(source, ""); err == nil {
		t.Fatal("expected missing archive directory error")
	}
	archivePath := filepath.Join(root, "missing_archive")
	if _, err := storeFile(source, archivePath); err == nil {
		t.Fatal("expected missing archive error")
	}
	if _, err := os.Stat(archivePath); !os.IsNotExist(err) {
		t.Fatal("missing archive was created")
	}
	if _, err := storeFile(source, source); err == nil {
		t.Fatal("expected non-directory archive error")
	}
}
