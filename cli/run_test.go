package cli

import (
	"bytes"
	"catalogue/archive"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	type testCase struct {
		name   string
		args   []string
		calls  []string
		exit   int
		stdout string
		stderr string
	}
	cases := []testCase{
		{
			name:   "Reject a missing subcommand",
			exit:   2,
			stderr: "Usage: catalogue",
		}, {
			name:   "Reject an unknown subcommand",
			args:   []string{"unknown"},
			exit:   2,
			stderr: "Unknown subcommand: unknown",
		}, {
			name:   "Show global help",
			args:   []string{"--help"},
			stderr: "Commands: ingest, search, init",
		}, {
			name:   "Reject ingestion without an archive",
			args:   []string{"ingest", "photo.jpg"},
			exit:   2,
			stderr: "An archive path is required",
		}, {
			name:   "Show ingest help without an archive",
			args:   []string{"ingest", "--help"},
			stderr: "--archive directory ingest",
		}, {
			name:   "Show search help without an archive",
			args:   []string{"search", "--help"},
			stderr: "--archive directory search",
		}, {
			name:   "Show init help without an archive",
			args:   []string{"init", "--help"},
			stderr: "--archive directory init",
		}, {
			name:   "Dispatch subcommand ingestion",
			args:   []string{"--archive", "/store", "ingest", "photo.jpg"},
			calls:  []string{"ingest"},
			stdout: ".+",
		}, {
			name:  "Dispatch subcommand search",
			args:  []string{"--archive", "/store", "search", "holiday"},
			calls: []string{"search"},
		}, {
			name:  "Dispatch subcommand init",
			args:  []string{"--archive", "/store", "init"},
			calls: []string{"init"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			var calls []string
			runtime := cliRuntime{
				stdin:  strings.NewReader(""),
				stdout: &stdout,
				stderr: &stderr,
				readFile: func(path string) ([]byte, error) {
					t.Fatalf("unexpected metadata read: %q", path)
					return nil, nil
				},
				commands: subCommands{
					ingest: func(
						source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
					) (archive.IngestResult, error) {
						calls = append(calls, "ingest")
						if source != "photo.jpg" || archivePath != "/store" ||
							metadata != "{}" || symlink {
							t.Errorf("ingest args: %q, %q, %q, %t",
								source, archivePath,
								metadata, symlink)
						}
						return archive.IngestResult{Path: "stored/photo"}, nil
					},
					search: func(
						query, archivePath string, _ archive.PendingPolicy,
					) (string, error, error) {
						calls = append(calls, "search")
						if archivePath != "/store" {
							t.Errorf("search args: %q", archivePath)
						}
						return "", nil, nil
					},
					init: func(archivePath string) error {
						calls = append(calls, "init")
						if archivePath != "/store" {
							t.Errorf("init args: %q", archivePath)
						}
						return nil
					},
				},
			}
			exit := runCLI(test.args, runtime)
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			if !slices.Equal(calls, test.calls) {
				t.Errorf("subcommands called %q, expected %q", calls, test.calls)
			}
			checkCLIOutput(t, &stdout, &stderr, test.stdout, test.stderr)
		})
	}
}

// checkCLIOutput matches each output stream against a regular expression.
// An empty pattern requires that stream to be empty.
func checkCLIOutput(
	t *testing.T,
	stdout, stderr *bytes.Buffer,
	outPattern, errPattern string,
) {
	t.Helper()
	outputs := []struct {
		name    string
		actual  string
		pattern string
	}{
		{"stdout", stdout.String(), outPattern},
		{"stderr", stderr.String(), errPattern},
	}
	for _, output := range outputs {
		pattern := output.pattern
		if pattern == "" {
			pattern = "^$"
		}
		matched, err := regexp.MatchString(pattern, output.actual)
		if err != nil {
			t.Fatalf("%s: invalid pattern %q: %v", output.name, pattern, err)
		}
		if !matched {
			t.Errorf("%s: got %q, expected pattern %q", output.name, output.actual, pattern)
		}
	}
}
