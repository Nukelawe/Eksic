package cli

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReadMetadataDefault(t *testing.T) {
	readFile := func(path string) ([]byte, error) {
		t.Fatalf("default metadata must not read a file: %q", path)
		return nil, nil
	}

	data, err := readMetadata("", nil, readFile)
	if err != nil { t.Fatal(err) }
	if string(data) != "{}" { t.Errorf("metadata %q, expected an empty object", data) }
}

func TestReadMetadataFile(t *testing.T) {
	cases := []struct {
		name     string
		filename string
	}{
		{name: "Read metadata from a file", filename: "metadata.json"},
		{name: "Read a file with braces in its name", filename: "{metadata}.json"},
		{name: "Treat a JSON looking argument as a filename", filename: "{}"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			const contents = `{"tags":{}}`
			reads := 0
			readFile := func(path string) ([]byte, error) {
				reads++
				if path != test.filename {
					t.Errorf("read %q, expected %q", path, test.filename)
				}
				return []byte(contents), nil
			}

			data, err := readMetadata(test.filename, nil, readFile)
			if err != nil { t.Fatal(err) }
			if reads != 1 { t.Errorf("file read %d times, expected 1", reads) }
			if string(data) != contents { t.Errorf("metadata %q, expected %q", data, contents) }
		})
	}
}

func TestReadMetadataStdin(t *testing.T) {
	cases := []struct {
		name     string
		contents string
	}{
		{name: "Read an object from standard input", contents: `{"tags":{"media":{}}}`},
		{name: "Preserve whitespace from standard input", contents: " \n {}\n"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			readFile := func(path string) ([]byte, error) {
				t.Fatalf("stdin metadata must not read a file: %q", path)
				return nil, nil
			}
			stdin := strings.NewReader(test.contents)

			data, err := readMetadata("-", stdin, readFile)
			if err != nil { t.Fatal(err) }
			if string(data) != test.contents {
				t.Errorf("metadata %q, expected %q", data, test.contents)
			}
		})
	}
}

func TestReadMetadataReadErrors(t *testing.T) {
	t.Run("Preserve a metadata file read error", func(t *testing.T) {
		readErr := errors.New("not found")
		readFile := func(path string) ([]byte, error) {
			return nil, readErr
		}

		data, err := readMetadata("missing.json", nil, readFile)
		if !errors.Is(err, readErr) {
			t.Errorf("error %v, expected wrapped %v", err, readErr)
		}
		if data != nil { t.Errorf("failed read returned metadata %q", data) }
	})

	t.Run("Preserve a standard input read error", func(t *testing.T) {
		readErr := errors.New("input failed")
		stdin := readerFunc(func(p []byte) (int, error) {
			return 0, readErr
		})
		readFile := func(path string) ([]byte, error) {
			t.Fatalf("stdin metadata must not read a file: %q", path)
			return nil, nil
		}

		data, err := readMetadata("-", stdin, readFile)
		if !errors.Is(err, readErr) {
			t.Errorf("error %v, expected wrapped %v", err, readErr)
		}
		if data != nil { t.Errorf("failed read returned metadata %q", data) }
	})
}

func TestReadMetadataRejectsInvalidJSON(t *testing.T) {
	cases := []struct {
		name     string
		contents string
	}{
		{name: "Reject malformed JSON", contents: "{"},
		{name: "Reject an array as the root value", contents: "[]"},
		{name: "Reject null as the root value", contents: "null"},
		{name: "Reject multiple JSON objects", contents: "{} {}"},
		{name: "Reject empty input", contents: ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			readFile := func(path string) ([]byte, error) {
				return []byte(test.contents), nil
			}

			data, err := readMetadata("metadata.json", nil, readFile)
			if err == nil { t.Fatal("expected rejection of invalid JSON metadata") }
			if data != nil { t.Errorf("invalid input returned metadata %q", data) }
		})
	}
}

type readerFunc func([]byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }

var _ io.Reader = readerFunc(nil)
