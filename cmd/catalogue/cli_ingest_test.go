package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRunIngest(t *testing.T) {
	type testCase struct {
		name      string
		args      []string
		archive   string
		stdin     string
		filename  string
		contents  string
		readErr   error
		ingestErr error
		result    string
		calls     int
		reads     int
		metadata  string
		symlink   bool
		exit      int
		stdout    bool
		stderr    bool
		message   string
	}
	cases := []testCase{
		{
			name:     "Ingestion receives default metadata",
			args:     []string{"photo.jpg"},
			archive:  "/store",
			calls:    1,
			metadata: "{}",
		}, {
			name:     "An empty metadata option uses the default",
			args:     []string{"--metadata", "", "photo.jpg"},
			archive:  "/store",
			calls:    1,
			metadata: "{}",
		}, {
			name:     "File metadata reaches ingestion",
			args:     []string{"--metadata", "metadata.json", "photo.jpg"},
			archive:  "/store",
			filename: "metadata.json",
			contents: `{"tags":{"media":{}}}`,
			reads:    1,
			calls:    1,
			metadata: `{"tags":{"media":{}}}`,
		}, {
			name:     "Standard input metadata reaches ingestion",
			args:     []string{"--metadata", "-", "photo.jpg"},
			archive:  "/store",
			stdin:    `{"tags":{}}`,
			calls:    1,
			metadata: `{"tags":{}}`,
		}, {
			name:     "The symlink option reaches ingestion",
			args:     []string{"--symlink", "photo.jpg"},
			archive:  "/store",
			calls:    1,
			metadata: "{}",
			symlink:  true,
		}, {
			name:     "The ingestion result is printed",
			args:     []string{"photo.jpg"},
			archive:  "/store",
			calls:    1,
			metadata: "{}",
			result:   "/store/photo.jpg",
			stdout:   true,
		}, {
			name:     "A file read failure is an execution error",
			args:     []string{"--metadata", "metadata.json", "photo.jpg"},
			archive:  "/store",
			filename: "metadata.json",
			readErr:  errors.New("permission denied"),
			reads:    1,
			exit:     1,
			stderr:   true,
			message:  "permission denied",
		}, {
			name:    "Invalid JSON is an execution error",
			args:    []string{"--metadata", "-", "photo.jpg"},
			archive: "/store",
			stdin:   "{",
			exit:    1,
			stderr:  true,
			message: "Invalid metadata",
		}, {
			name:      "An ingestion failure is reported",
			args:      []string{"photo.jpg"},
			archive:   "/store",
			calls:     1,
			metadata:  "{}",
			ingestErr: errors.New("disk full"),
			result:    "ignored",
			exit:      1,
			stderr:    true,
			message:   "disk full",
		}, {
			name:    "Reject a missing source before reading metadata",
			args:    []string{"--metadata", "metadata.json"},
			archive: "/store",
			exit:    2,
			stderr:  true,
			message: "Usage:",
		}, {
			name: "Reject multiple sources before reading metadata",
			args: []string{
				"--metadata", "metadata.json", "photo.jpg", "other.jpg",
			},
			archive: "/store",
			exit:    2,
			stderr:  true,
			message: "Usage:",
		}, {
			name:    "Reject a missing archive before reading metadata",
			args:    []string{"--metadata", "metadata.json", "photo.jpg"},
			exit:    2,
			stderr:  true,
			message: "An archive path is required",
		}, {
			name:    "Help without an archive does not read metadata",
			args:    []string{"--metadata", "metadata.json", "--help"},
			stderr:  true,
			message: "Usage:",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			calls, reads := 0, 0
			runtime := cliRuntime{
				stdin:  strings.NewReader(test.stdin),
				stdout: &stdout,
				stderr: &stderr,
				commands: subCommands{ingest: func(
					source, archive, metadata string, symlink bool,
				) (string, error) {
					calls++
					if source != "photo.jpg" ||
						archive != test.archive {
						t.Errorf("source %q, archive %q; "+
							"expected photo.jpg, %s",
							source, archive, test.archive)
					}
					if metadata != test.metadata {
						t.Errorf("metadata %q, expected %q",
							metadata, test.metadata)
					}
					if symlink != test.symlink {
						t.Errorf("symlink %t, expected %t",
							symlink, test.symlink)
					}
					return test.result, test.ingestErr
				}},
				reader: func(path string) ([]byte, error) {
					reads++
					if path != test.filename {
						t.Errorf("read %q, expected %q",
							path, test.filename)
					}
					return []byte(test.contents), test.readErr
				},
			}
			exit := runIngest(test.args, test.archive, runtime)
			if calls != test.calls {
				t.Errorf("ingestion called %d times, expected %d",
					calls, test.calls)
			}
			if reads != test.reads {
				t.Errorf("file read %d times, expected %d",
					reads, test.reads)
			}
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			checkCLIOutput(t, &stdout, &stderr, test.stdout, test.stderr)
			if test.stdout && stdout.String() != test.result+"\n" {
				t.Errorf("stdout %q, expected %q",
					stdout.String(), test.result+"\n")
			}
			if test.message != "" &&
				!strings.Contains(stderr.String(), test.message) {
				t.Errorf("stderr %q does not contain %q",
					stderr.String(), test.message)
			}
		})
	}
}
