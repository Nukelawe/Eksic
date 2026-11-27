package cli

import (
	"bytes"
	"catalogue/archive"
	"errors"
	"strings"
	"testing"
)

func TestRunIngestArguments(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		archive string
		exit    int
		stderr  string
	}{
		{
			name:    "Reject a missing source before reading metadata",
			args:    []string{"--metadata", "metadata.json"},
			archive: "/store",
			exit:    2,
			stderr:  "Usage:",
		}, {
			name:    "Reject multiple sources before reading metadata",
			args:    []string{"--metadata", "metadata.json", "photo.jpg", "other.jpg"},
			archive: "/store",
			exit:    2,
			stderr:  "Usage:",
		}, {
			name:   "Reject a missing archive before reading metadata",
			args:   []string{"--metadata", "metadata.json", "photo.jpg"},
			exit:   2,
			stderr: "An archive path is required",
		}, {
			name:   "Help without an archive does not read metadata",
			args:   []string{"--metadata", "metadata.json", "--help"},
			stderr: "Usage:",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			runtime := cliRuntime{
				stdout: &stdout,
				stderr: &stderr,
				readFile: func(path string) ([]byte, error) {
					t.Fatalf("must not read metadata: %q", path)
					return nil, nil
				},
				commands: subCommands{ingest: func(
					source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
				) (archive.IngestResult, error) {
					t.Fatal("must not call ingestion")
					return archive.IngestResult{Path: "stored/photo"}, nil
				}},
			}

			exit := runIngest(test.args, test.archive, runtime)
			if exit != test.exit { t.Errorf("exit %d, expected %d", exit, test.exit) }
			checkCLIOutput(t, &stdout, &stderr, "", test.stderr)
		})
	}
}

func TestRunIngestOptions(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		symlink bool
	}{
		{
			name: "Ingestion receives default metadata and no symlink request",
			args: []string{"photo.jpg"},
		}, {
			name: "An empty metadata option uses the default",
			args: []string{"--metadata", "", "photo.jpg"},
		}, {
			name:    "The symlink option reaches ingestion",
			args:    []string{"--symlink", "photo.jpg"},
			symlink: true,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			calls := 0
			runtime := cliRuntime{
				stdout: &stdout,
				stderr: &stderr,
				readFile: func(path string) ([]byte, error) {
					t.Fatalf("default metadata must not read a file: %q", path)
					return nil, nil
				},
				commands: subCommands{ingest: func(
					source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
				) (archive.IngestResult, error) {
					calls++
					if source != "photo.jpg" { t.Errorf("unexpected source %q", source) }
					if archivePath != "/store" { t.Errorf("unexpected archive %q", archivePath) }
					if metadata != "{}" { t.Errorf("expected default metadata, got %q", metadata) }
					if symlink != test.symlink {
						t.Errorf("symlink %t, expected %t", symlink, test.symlink)
					}
					return archive.IngestResult{Path: "stored/photo"}, nil
				}},
			}

			exit := runIngest(test.args, "/store", runtime)
			if exit != 0 { t.Errorf("exit %d, expected 0", exit) }
			if calls != 1 { t.Errorf("ingestion called %d times, expected 1", calls) }
			checkCLIOutput(t, &stdout, &stderr, ".+", "")
		})
	}
}

func TestRunIngestMetadataInput(t *testing.T) {
	t.Run("File metadata reaches ingestion", func(t *testing.T) {
		const contents = `{"tags":{"media":{}}}`
		var stdout, stderr bytes.Buffer
		reads, calls := 0, 0
		runtime := cliRuntime{
			stdout: &stdout,
			stderr: &stderr,
			readFile: func(path string) ([]byte, error) {
				reads++
				if path != "metadata.json" { t.Errorf("unexpected metadata file %q", path) }
				return []byte(contents), nil
			},
			commands: subCommands{ingest: func(
				source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
			) (archive.IngestResult, error) {
				calls++
				if metadata != contents {
					t.Errorf("metadata %q, expected %q", metadata, contents)
				}
				return archive.IngestResult{Path: "stored/photo"}, nil
			}},
		}

		args := []string{"--metadata", "metadata.json", "photo.jpg"}
		exit := runIngest(args, "/store", runtime)
		if exit != 0 { t.Errorf("exit %d, expected 0", exit) }
		if reads != 1 { t.Errorf("metadata read %d times, expected 1", reads) }
		if calls != 1 { t.Errorf("ingestion called %d times, expected 1", calls) }
		checkCLIOutput(t, &stdout, &stderr, ".+", "")
	})

	t.Run("Standard input metadata reaches ingestion", func(t *testing.T) {
		const contents = `{"tags":{}}`
		var stdout, stderr bytes.Buffer
		calls := 0
		runtime := cliRuntime{
			stdin:  strings.NewReader(contents),
			stdout: &stdout,
			stderr: &stderr,
			readFile: func(path string) ([]byte, error) {
				t.Fatalf("stdin metadata must not read a file: %q", path)
				return nil, nil
			},
			commands: subCommands{ingest: func(
				source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
			) (archive.IngestResult, error) {
				calls++
				if metadata != contents {
					t.Errorf("metadata %q, expected %q", metadata, contents)
				}
				return archive.IngestResult{Path: "stored/photo"}, nil
			}},
		}

		args := []string{"--metadata", "-", "photo.jpg"}
		exit := runIngest(args, "/store", runtime)
		if exit != 0 { t.Errorf("exit %d, expected 0", exit) }
		if calls != 1 { t.Errorf("ingestion called %d times, expected 1", calls) }
		checkCLIOutput(t, &stdout, &stderr, ".+", "")
	})
}

func TestRunIngestMetadataErrors(t *testing.T) {
	t.Run("A file read failure prevents ingestion", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		reads := 0
		runtime := cliRuntime{
			stdout: &stdout,
			stderr: &stderr,
			readFile: func(path string) ([]byte, error) {
				reads++
				if path != "metadata.json" { t.Errorf("unexpected metadata file %q", path) }
				return nil, errors.New("permission denied")
			},
			commands: subCommands{ingest: func(
				source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
			) (archive.IngestResult, error) {
				t.Fatal("must not ingest after a metadata read failure")
				return archive.IngestResult{Path: "stored/photo"}, nil
			}},
		}

		args := []string{"--metadata", "metadata.json", "photo.jpg"}
		exit := runIngest(args, "/store", runtime)
		if exit != 1 { t.Errorf("exit %d, expected 1", exit) }
		if reads != 1 { t.Errorf("metadata read %d times, expected 1", reads) }
		checkCLIOutput(t, &stdout, &stderr, "", "permission denied")
	})

	t.Run("Invalid JSON prevents ingestion", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		runtime := cliRuntime{
			stdin:  strings.NewReader("{"),
			stdout: &stdout,
			stderr: &stderr,
			readFile: func(path string) ([]byte, error) {
				t.Fatalf("stdin metadata must not read a file: %q", path)
				return nil, nil
			},
			commands: subCommands{ingest: func(
				source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
			) (archive.IngestResult, error) {
				t.Fatal("must not ingest invalid metadata")
				return archive.IngestResult{Path: "stored/photo"}, nil
			}},
		}

		args := []string{"--metadata", "-", "photo.jpg"}
		exit := runIngest(args, "/store", runtime)
		if exit != 1 { t.Errorf("exit %d, expected 1", exit) }
		checkCLIOutput(t, &stdout, &stderr, "", "Loading metadata")
	})
}

func TestRunIngestResults(t *testing.T) {
	cases := []struct {
		name   string
		result archive.IngestResult
		err    error
		exit   int
		stdout string
		stderr string
	}{
		{
			name:   "Print a new ingestion as JSON",
			result: archive.IngestResult{Path: "stored/photo"},
			stdout: `^\{"path":"stored/photo","duplicate":false\}\n$`,
		}, {
			name:   "Print a reused duplicate in the same JSON format",
			result: archive.IngestResult{Path: "stored/photo", Duplicate: true},
			stdout: `^\{"path":"stored/photo","duplicate":true\}\n$`,
		}, {
			name: "Print recovery of a missing database record",
			result: archive.IngestResult{
				Path: "stored/photo", Duplicate: true, Recovered: true,
			},
			stdout: `^\{"path":"stored/photo","duplicate":true,"recovered":true\}\n$`,
		}, {
			name:   "Report an ingestion failure without printing a result",
			result: archive.IngestResult{Path: "unconfirmed/file"},
			err:    errors.New("disk full"),
			exit:   1,
			stderr: "disk full",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			calls := 0
			runtime := cliRuntime{
				stdout: &stdout,
				stderr: &stderr,
				commands: subCommands{ingest: func(
					source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
				) (archive.IngestResult, error) {
					calls++
					return test.result, test.err
				}},
			}

			exit := runIngest([]string{"photo.jpg"}, "/store", runtime)
			if exit != test.exit { t.Errorf("exit %d, expected %d", exit, test.exit) }
			if calls != 1 { t.Errorf("ingestion called %d times, expected 1", calls) }
			checkCLIOutput(t, &stdout, &stderr, test.stdout, test.stderr)
		})
	}
}

func TestRunIngestOutputFailure(t *testing.T) {
	var stderr bytes.Buffer
	runtime := cliRuntime{
		stdout: writerFunc(func(data []byte) (int, error) {
			return 0, errors.New("output failed")
		}),
		stderr: &stderr,
		commands: subCommands{ingest: func(
			source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
		) (archive.IngestResult, error) {
			return archive.IngestResult{Path: "stored/photo"}, nil
		}},
	}

	exit := runIngest([]string{"photo.jpg"}, "/store", runtime)
	if exit != 1 { t.Errorf("exit %d, expected 1", exit) }
	want := "Writing the result after successful ingestion: output failed\n"
	if stderr.String() != want { t.Errorf("stderr %q, expected %q", stderr.String(), want) }
}

type writerFunc func([]byte) (int, error)

func (write writerFunc) Write(data []byte) (int, error) { return write(data) }

func TestRunIngestWarnsAfterSuccessfulArchive(t *testing.T) {
	var stdout, stderr bytes.Buffer
	runtime := cliRuntime{
		stdout: &stdout,
		stderr: &stderr,
		commands: subCommands{ingest: func(
			source, archivePath, metadata string, symlink bool, _ archive.PendingPolicy,
		) (archive.IngestResult, error) {
			return archive.IngestResult{
				Path: "stored/photo",
				Warning: errors.New(
					`removing staged file: remove /store/.staging-photo: permission denied`,
				),
			}, nil
		}},
	}

	if exit := runIngest([]string{"photo.jpg"}, "/store", runtime); exit != 0 {
		t.Errorf("exit %d, expected 0", exit)
	}
	if want := `{"path":"stored/photo","duplicate":false}` + "\n"; stdout.String() != want {
		t.Errorf("stdout %q, expected %q", stdout.String(), want)
	}
	wantWarning := `warning: removing staged file: remove /store/.staging-photo:` +
		" permission denied\n"
	if stderr.String() != wantWarning {
		t.Errorf("stderr %q, expected %q", stderr.String(), wantWarning)
	}
}
