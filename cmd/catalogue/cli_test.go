package main

import (
	"bytes"
	"strings"
	"testing"
	"fmt"
)

func TestCLI(t *testing.T) {
	type testCase struct {
		name        string
		args        []string
		callsIngest int
		callsSearch int
		exit        int
		message     string
	}
	cases := []testCase{
		{
			name:    "Reject a missing subcommand",
			exit:    2,
			message: "Usage: catalogue",
		}, {
			name:    "Reject an unknown subcommand",
			args:    []string{"unknown"},
			exit:    2,
			message: "Unknown subcommand: unknown",
		}, {
			name:    "Show global help",
			args:    []string{"--help"},
			message: "Commands: ingest, search",
		}, {
			name:    "Reject ingestion without an archive",
			args:    []string{"ingest", "photo.jpg"},
			exit:    2,
			message: "An archive path is required",
		}, {
			name:    "Show ingest help without an archive",
			args:    []string{"ingest", "--help"},
			message: "--archive directory ingest",
		}, {
			name:    "Show search help without an archive",
			args:    []string{"search", "--help"},
			message: "--archive directory search",
		}, {
			name:    "Dispatch ingestion with the global archive",
			args:    []string{"--archive", "/store", "ingest", "photo.jpg"},
			callsIngest:   1,
		}, {
			name:    "Dispatch the search scaffold",
			args:    []string{"--archive", "/store", "search", "holiday"},
			exit:    1, callsSearch: 1,
			message: "Search is not implemented",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			callsIngest, callsSearch := 0, 0
			runtime := cliRuntime{
				stdin:  strings.NewReader(""),
				stdout: &stdout,
				stderr: &stderr,
				reader: func(path string) ([]byte, error) {
					t.Fatalf("unexpected metadata read: %q", path)
					return nil, nil
				},
				commands: subCommands{
					ingest: func(source, archive, metadata string, symlink bool) (string, error) {
						callsIngest++
						if source != "photo.jpg" || archive != "/store" ||
							metadata != "{}" || symlink {
							t.Errorf("ingest args: %q, %q, %q, %t",
								source, archive,
								metadata, symlink)
						}
						return "", nil
					},
					search: func(query, archive string) (string, error) {
						callsSearch++
						return "", fmt.Errorf("Search is not implemented")
					},
				},
			}
			exit := runCLI(test.args, runtime)
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			if callsIngest != test.callsIngest {
				t.Errorf("ingestion called %d times, expected %d",
					callsIngest, test.callsIngest)
			}
			if callsSearch != test.callsSearch {
				t.Errorf("search called %d times, expected %d",
					callsSearch, test.callsSearch)
			}
			checkCLIOutput(t, &stdout, &stderr, false, test.message != "")
			if test.message != "" &&
				!strings.Contains(stderr.String(), test.message) {
				t.Errorf("stderr %q does not contain %q",
					stderr.String(), test.message)
			}
		})
	}
}

func checkCLIOutput(
	t *testing.T,
	stdout, stderr *bytes.Buffer,
	wantStdout, wantStderr bool,
) {
	t.Helper()
	if stdout.Len() == 0 && wantStdout {
		t.Error("stdout: expected output, got none")
	} else if stdout.Len() > 0 && !wantStdout {
		t.Errorf("stdout: expected no output, got %q", stdout.String())
	}
	if stderr.Len() == 0 && wantStderr {
		t.Error("stderr: expected output, got none")
	} else if stderr.Len() > 0 && !wantStderr {
		t.Errorf("stderr: expected no output, got %q", stderr.String())
	}
}
