package archive

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenRegularFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source")
	content := "content"
	contentSize := int64(len(content))
	if err := os.WriteFile(path, []byte(content), 0600); err != nil { t.Fatal(err) }
	cases := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{
			name: "Open a regular file and return its metadata",
			path: path,
		}, {
			name:    "Reject a directory",
			path:    root, // the temp directory
			wantErr: true,
		}, {
			name:    "Report a missing file",
			path:    filepath.Join(root, "missing"),
			wantErr: true,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			file, info, err := openRegularFile(test.path)
			if file != nil {
				defer file.Close()
			}
			if (err != nil) != test.wantErr {
				t.Fatalf("error %v, expected error=%t", err, test.wantErr)
			}
			if test.wantErr {
				if file != nil || info != nil {
					t.Error("failed open returned a file or metadata")
				}
				return
			}
			if file == nil || info == nil || !info.Mode().IsRegular() {
				t.Fatal("expected an open regular file with metadata")
			}
			if info.Size() != contentSize {
				t.Errorf("file size %d, expected %d", info.Size(), contentSize)
			}
			data, err := io.ReadAll(file)
			if err != nil || string(data) != content {
				t.Errorf("read %q with error %v, expected %q",
					data, err, content)
			}
		})
	}
}

func TestCheckUnchanged(t *testing.T) {
	content := "content"
	cases := []struct {
		name      string
		change    func(*os.File) error
		wantError bool
	}{
		{
			name: "Accept unchanged metadata",
		}, {
			name:      "Detect a changed size",
			wantError: true,
			change: func(file *os.File) error {
				_, err := file.WriteAt([]byte("extra"), int64(len(content)))
				return err
			},
		}, {
			name:      "Detect a changed modification time",
			wantError: true,
			change: func(file *os.File) error {
				// Change the timestamp independently of the file contents.
				stamp := time.Unix(100, 0)
				return os.Chtimes(file.Name(), stamp, stamp)
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			file := makeTestFile(t, content)
			before, err := file.Stat()
			if err != nil { t.Fatal(err) }
			if test.change != nil {
				if err := test.change(file); err != nil { t.Fatal(err) }
			}
			err = checkUnchanged(file, before)
			if (err != nil) != test.wantError {
				t.Errorf("error %v, expected error=%t", err, test.wantError)
			}
		})
	}
}

func TestCheckUnchangedClosedFile(t *testing.T) {
	file := makeTestFile(t, "content")
	before, err := file.Stat()
	if err != nil { t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }

	err = checkUnchanged(file, before)
	if !errors.Is(err, os.ErrClosed) {
		t.Errorf("error %v, expected a closed file error", err)
	}
}

func TestCopyAndHash(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{
			name: "Hash an empty file",
		}, {
			name:    "Rewind and copy a complete file",
			content: "content",
		}, {
			name:    "Copy content across buffer boundaries",
			content: strings.Repeat("example", 20000),
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			source := makeTestFile(t, test.content)
			var destination bytes.Buffer
			checksum, size, err := copyAndHash(&destination, source)
			if err != nil { t.Fatal(err) }
			if destination.String() != test.content {
				t.Error("copied content differs from the source")
			}
			if size != int64(len(test.content)) {
				t.Errorf("copied content is %d bytes, expected %d",
					size, len(test.content))
			}
			wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(test.content)))
			if checksum != wantHash {
				t.Errorf("checksum %q, expected %q", checksum, wantHash)
			}
			// Rehash the same open file to verify rewinding and continued usability.
			secondHash, secondSize, err := copyAndHash(io.Discard, source)
			if err != nil || secondHash != checksum || secondSize != size {
				t.Errorf("second hash: %q, %d, %v", secondHash, secondSize, err)
			}
		})
	}
}

func TestCopyAndHashErrors(t *testing.T) {
	t.Run("Preserve a destination write error", func(t *testing.T) {
		source := makeTestFile(t, "content")
		writeErr := errors.New("destination full")
		writer := fileWriterFunc(func(p []byte) (int, error) {
			return 0, writeErr
		})
		_, _, err := copyAndHash(writer, source)
		if !errors.Is(err, writeErr) {
			t.Errorf("error %v, expected wrapped write error", err)
		}
	})
	t.Run("Reject a source modified during copying", func(t *testing.T) {
		source := makeTestFile(t, "content")
		writer := fileWriterFunc(func(p []byte) (int, error) {
			stamp := time.Unix(100, 0)
			if err := os.Chtimes(source.Name(), stamp, stamp); err != nil {
				return 0, err
			}
			return len(p), nil
		})
		_, _, err := copyAndHash(writer, source)
		if err == nil || err.Error() != fmt.Sprintf(fileChangedMessage, source.Name()) {
			t.Errorf("error %v, expected a changed source error", err)
		}
	})
	t.Run("Report a closed source", func(t *testing.T) {
		source := makeTestFile(t, "content")
		if err := source.Close(); err != nil { t.Fatal(err) }
		_, _, err := copyAndHash(io.Discard, source)
		if !errors.Is(err, os.ErrClosed) {
			t.Errorf("error %v, expected a closed file error", err)
		}
	})
}

func TestEqualFiles(t *testing.T) {
	boundary := strings.Repeat("a", 64*1024)
	cases := []struct {
		name   string
		first  string
		second string
		equal  bool
	}{
		{
			name:  "Compare empty files",
			equal: true,
		}, {
			name:  "Detect different bytes",
			first: "content", second: "changed",
		}, {
			name:  "Detect a shorter first file",
			first: "a", second: "aa",
		}, {
			name:  "Detect a shorter second file",
			first: "aa", second: "a",
		}, {
			name:  "Compare exact buffer boundaries",
			first: boundary, second: boundary, equal: true,
		}, {
			name:  "Detect differences after a full buffer",
			first: boundary + "a", second: boundary + "b",
		}, {
			name:  "Detect extra bytes after a full buffer",
			first: boundary, second: boundary + "a",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			first := makeTestFile(t, test.first)
			second := makeTestFile(t, test.second)
			equal, err := equalFiles(first, second)
			if err != nil { t.Fatal(err) }
			if equal != test.equal {
				t.Errorf("equal=%t, expected %t", equal, test.equal)
			}
		})
	}
}

func TestEqualFilesRewindsBothFiles(t *testing.T) {
	first := makeTestFile(t, "content")
	second := makeTestFile(t, "content")
	// Different starting positions expose a failure to rewind either file.
	if _, err := first.Seek(-1, io.SeekEnd); err != nil { t.Fatal(err) }
	if _, err := second.Seek(-3, io.SeekEnd); err != nil { t.Fatal(err) }

	equal, err := equalFiles(first, second)
	if err != nil { t.Fatal(err) }
	if !equal { t.Error("identical contents must compare equal despite different offsets") }
}

// makeTestFile returns an open temporary file positioned after its contents.
// The test owns the handle; cleanup closes it automatically.
func makeTestFile(t *testing.T, content string) *os.File {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "source-*")
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { file.Close() })
	if _, err := file.WriteString(content); err != nil { t.Fatal(err) }
	return file
}

type fileWriterFunc func([]byte) (int, error)

func (write fileWriterFunc) Write(p []byte) (int, error) {
	return write(p)
}
