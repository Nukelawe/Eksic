package archive

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStageFile(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{name: "Stage an empty file"},
		{name: "Stage a text file", content: "An archive example.\n"},
		{
			name:    "Stage a file spanning several copy buffers",
			content: strings.Repeat("An archive example.\n", 10000),
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := makeTestFile(t, test.content)
			info, err := source.Stat()
			if err != nil { t.Fatal(err) }
			directory := filepath.Join("incoming", "batch")

			staged, err := stageFile(source, root, directory)
			if err != nil { t.Fatal(err) }
			t.Cleanup(func() { os.Remove(staged.Path) })

			t.Run("Reports the copied size and checksum", func(t *testing.T) {
				if staged.SizeBytes != int64(len(test.content)) {
					t.Errorf("size %d, expected %d", staged.SizeBytes, len(test.content))
				}
				checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(test.content)))
				if staged.Sha256 != checksum {
					t.Errorf("checksum %q, expected %q", staged.Sha256, checksum)
				}
			})

			t.Run("Creates one temporary file in the requested directory", func(t *testing.T) {
				wantDirectory := filepath.Join(root, directory)
				if filepath.Dir(staged.Path) != wantDirectory {
					t.Errorf("staged file is in the wrong directory: %q", staged.Path)
				}
				checkArchiveEntries(t, wantDirectory, []string{filepath.Base(staged.Path)})
			})

			t.Run("Copies the original file contents", func(t *testing.T) {
				contents, err := os.ReadFile(staged.Path)
				if err != nil { t.Fatal(err) }
				if string(contents) != test.content {
					t.Error("staged contents differ from source contents")
				}
			})

			t.Run("Leaves the source open and unchanged", func(t *testing.T) {
				if err := checkUnchanged(source, info); err != nil { t.Fatal(err) }
				if _, err := source.Seek(0, io.SeekStart); err != nil { t.Fatal(err) }
				contents, err := io.ReadAll(source)
				if err != nil { t.Fatal(err) }
				if string(contents) != test.content {
					t.Error("staging changed source contents")
				}
			})
		})
	}
}

func TestStageFileFailure(t *testing.T) {
	cases := []struct {
		name     string
		existing int // Directory levels present before staging.
	}{
		{name: "Remove new directories after a source read failure"},
		{name: "Preserve an existing parent directory", existing: 1},
		{name: "Preserve two existing directory levels", existing: 2},
		{name: "Preserve all existing directories", existing: 3},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			parts := []string{"incoming", "batch", "selected"}
			parent := root
			for _, part := range parts[:test.existing] {
				parent = filepath.Join(parent, part)
				if err := os.Mkdir(parent, 0700); err != nil { t.Fatal(err) }
			}
			before := archiveTree(t, root)
			source := makeTestFile(t, "content")
			if err := source.Close(); err != nil { t.Fatal(err) }

			staged, err := stageFile(source, root, filepath.Join(parts...))
			if err == nil { t.Fatal("expected staging to fail") }
			if staged.Path != "" {
				t.Errorf("failed staging returned usable path %q", staged.Path)
			}
			after := archiveTree(t, root)
			if !slices.Equal(before, after) {
				t.Errorf("archive entries %q, expected %q", after, before)
			}
		})
	}
}

func TestStageFileCreationFailure(t *testing.T) {
	root := t.TempDir()
	source := makeTestFile(t, "content")
	directory := filepath.Join("incoming", "batch")
	blocked := filepath.Join(root, directory)
	if err := os.MkdirAll(filepath.Dir(blocked), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(blocked, []byte("keep"), 0600); err != nil { t.Fatal(err) }
	before := archiveTree(t, root)

	staged, err := stageFile(source, root, directory)

	t.Run("Reports failure without a usable staged path", func(t *testing.T) {
		if err == nil { t.Fatal("expected temporary file creation to fail") }
		if staged.Path != "" { t.Errorf("failed staging returned path %q", staged.Path) }
	})

	t.Run("Preserves the blocking file contents", func(t *testing.T) {
		contents, err := os.ReadFile(blocked)
		if err != nil { t.Fatal(err) }
		if string(contents) != "keep" { t.Error("staging modified the existing file") }
	})

	t.Run("Leaves the directory tree unchanged", func(t *testing.T) {
		if after := archiveTree(t, root); !slices.Equal(before, after) {
			t.Errorf("archive entries %q, expected %q", after, before)
		}
	})

	t.Run("Leaves the source open", func(t *testing.T) {
		if _, err := source.Stat(); err != nil {
			t.Errorf("staging closed the caller's source: %v", err)
		}
	})
}

func archiveTree(t *testing.T, root string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil { return err }
		if path != root {
			relative, err := filepath.Rel(root, path)
			if err != nil { return err }
			entries = append(entries, relative)
		}
		return nil
	})
	if err != nil { t.Fatal(err) }
	return entries
}
