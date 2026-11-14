package main

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReadMetadata(t *testing.T) {
	type testCase struct {
		name      string
		input     string
		filename  string
		contents  string
		readErr   error
		wantError bool
		num_calls int
		stdin     bool
	}
	cases := []testCase{
		{
			name:     "Read metadata from a file",
			input:    "metadata.json",
			filename: "metadata.json",
			contents: `{"tags":{}}`, num_calls: 1,
		}, {
			name:     "Read a file with braces in its name",
			input:    "{metadata}.json",
			filename: "{metadata}.json",
			contents: `{}`, num_calls: 1,
		}, {
			name:      "Treat a JSON looking argument as a filename",
			input:     `{}`,
			filename:  `{}`,
			readErr:   errors.New("not found"),
			wantError: true, num_calls: 1,
		}, {
			name:     "Read an object from standard input",
			input:    "-",
			stdin:    true,
			contents: `{"tags":{"media":{}}}`,
		}, {
			name:     "Preserve whitespace from standard input",
			input:    "-",
			stdin:    true,
			contents: " \n {}\n",
		}, {
			name:      "Report a standard input read failure",
			input:     "-",
			stdin:     true,
			readErr:   errors.New("input failed"),
			wantError: true,
		}, {
			name:      "Report a missing metadata file",
			input:     "missing.json",
			filename:  "missing.json",
			readErr:   errors.New("not found"),
			wantError: true, num_calls: 1,
		}, {
			name:     "An empty argument uses an empty object",
			input:    "",
			contents: `{}`,
		}, {
			name:      "Reject invalid JSON in a file",
			input:     "metadata.json",
			filename:  "metadata.json",
			contents:  `{`,
			wantError: true, num_calls: 1,
		}, {
			name:      "Reject an array as the root value",
			input:     "metadata.json",
			filename:  "metadata.json",
			contents:  `[]`,
			wantError: true, num_calls: 1,
		}, {
			name:      "Reject null as the root value",
			input:     "metadata.json",
			filename:  "metadata.json",
			contents:  `null`,
			wantError: true, num_calls: 1,
		}, {
			name:      "Reject multiple JSON objects",
			input:     "-",
			stdin:     true,
			contents:  `{} {}`,
			wantError: true,
		}, {
			name:      "Reject empty standard input",
			input:     "-",
			stdin:     true,
			wantError: true,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			readFile := func(path string) ([]byte, error) {
				calls++
				if test.filename == "" || path != test.filename {
					t.Fatalf("unexpected file read: %q", path)
				}
				return []byte(test.contents), test.readErr
			}
			stdinRead := false
			input := strings.NewReader(test.contents)
			stdin := readerFunc(func(p []byte) (int, error) {
				stdinRead = true
				if !test.stdin {
					t.Fatal("stdin must not be read for file input")
				}
				if test.readErr != nil {
					return 0, test.readErr
				}
				return input.Read(p)
			})
			data, err := readMetadata(test.input, stdin, readFile)
			if (err != nil) != test.wantError {
				t.Fatalf("got error %v; expected error=%t",
					err, test.wantError)
			}
			if calls != test.num_calls {
				t.Errorf("file read %d times; expected %d",
					calls, test.num_calls)
			}
			if stdinRead != test.stdin {
				t.Errorf("stdin read=%t; expected %t",
					stdinRead, test.stdin)
			}
			if err == nil && string(data) != test.contents {
				t.Errorf("got metadata %q; expected %q",
					data, test.contents)
			}
			if test.readErr != nil && !errors.Is(err, test.readErr) {
				t.Errorf("expected wrapped read error %v, got %v",
					test.readErr, err)
			}
		})
	}
}

type readerFunc func([]byte) (int, error)

func (read readerFunc) Read(p []byte) (int, error) { return read(p) }

var _ io.Reader = readerFunc(nil)
