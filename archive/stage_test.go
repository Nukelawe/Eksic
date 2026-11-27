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
			existingDirs := []string{"existing1", "existing2"}
			newDirs := []string{"new1", "new2"}
			allDirs := append(existingDirs, newDirs...)
			existingDirPath := filepath.Join(root, filepath.Join(existingDirs...))
			if err := os.MkdirAll(existingDirPath, 0700); err != nil { t.Fatal(err) }
			directory := filepath.Join(filepath.Join(allDirs...))

			staged, createdDirs, err := stageFile(source, root, directory)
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

			t.Run("Reports created directories in creation order", func(t *testing.T) {
				wantedDirs := []string{
					filepath.Join(existingDirPath, "new1"),
					filepath.Join(existingDirPath, "new1", "new2"),
				}
				if !slices.Equal(createdDirs, wantedDirs) {
					t.Errorf("created directories %q, expected %q", createdDirs, wantedDirs)
				}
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

func TestStageFileReportsCreatedPathsOnSourceFailure(t *testing.T) {
	root := t.TempDir()
	source := makeTestFile(t, "content")
	if err := source.Close(); err != nil { t.Fatal(err)}

	directory := filepath.Join("2020", "11", "3")
	staged, createdDirs, err := stageFile(source, root, directory)
	if err == nil { t.Fatal("expected staging to fail") }

	// Verify that the returned paths allow the caller to clean up.
	if err := os.Remove(staged.Path); err != nil { t.Fatal(err) }
	for i := len(createdDirs) - 1; i >= 0; i-- {
		if err := os.Remove(createdDirs[i]); err != nil { t.Fatal(err) }
	}
	checkArchiveEntries(t, root, []string{})
}

func TestStageFileCreationFailure(t *testing.T) {
	root := t.TempDir()
	source := makeTestFile(t, "content")
	directory := filepath.Join("incoming", "batch")
	blocked := filepath.Join(root, directory)
	if err := os.MkdirAll(filepath.Dir(blocked), 0700); err != nil { t.Fatal(err) }
	if err := os.WriteFile(blocked, []byte("keep"), 0600); err != nil { t.Fatal(err) }
	before := archiveTree(t, root)

	staged, _, err := stageFile(source, root, directory)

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

func TestStageFileRejectsSymlinkDirectory(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	source := makeTestFile(t, "content")
	staged, createdDirs, err := stageFile(source, root, filepath.Join("alias", "date"))
	if err == nil || !strings.Contains(err.Error(), "must not be a symlink") {
		t.Fatalf("unexpected staging error: %v", err)
	}
	if staged.Path != "" || len(createdDirs) != 0 {
		t.Errorf("staging created paths through a symlink: %q, %q", staged.Path, createdDirs)
	}
	checkArchiveEntries(t, target, nil)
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
