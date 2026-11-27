package cli

import (
	"catalogue/archive"
	"bytes"
	"errors"
	"testing"
)

func TestRunSearch(t *testing.T) {
	type testCase struct {
		name    string
		args    []string
		archive string
		exit    int
		stderr  string
		stdout  string
		result  string
		err     error
		calls   int
	}
	cases := []testCase{
		{
			name:    "Reject a missing query",
			archive: "/store",
			exit:    2,
			stderr:  "Usage:",
		}, {
			name:    "Reject multiple queries",
			args:    []string{"holiday", "photos"},
			archive: "/store",
			exit:    2,
			stderr:  "Usage:",
		}, {
			name:   "Reject a missing archive",
			args:   []string{"photos"},
			exit:   2,
			stderr: "An archive path is required",
		}, {
			name:   "Show help without an archive",
			args:   []string{"--help"},
			stderr: "Usage:",
		}, {
			name:    "Announce failure",
			args:    []string{"photos"},
			archive: "/store",
			exit:    1,
			calls:   1,
			stderr:  "invalid JSON",
			err:     errors.New("invalid JSON"),
		}, {
			name:    "Print output on success",
			args:    []string{"photos"},
			archive: "/store",
			result:  "photo.png",
			stdout:  `^photo\.png$`,
			calls:   1,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			calls := 0
			runtime := cliRuntime{
				stdout: &stdout,
				stderr: &stderr,
				commands: subCommands{
					search: func(
						query, archivePath string, _ archive.PendingPolicy,
					) (string, error, error) {
						calls++
						if archivePath != "/store" || query != "photos" {
							t.Errorf("search args: (%q, %q), expected (%q, %q)",
								query, archivePath, "photos", "/store")
						}
						return test.result, nil, test.err
					},
				},
			}
			exit := runSearch(test.args, test.archive, runtime)
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			checkCLIOutput(t, &stdout, &stderr, test.stdout, test.stderr)
			if calls != test.calls {
				t.Errorf("search called %d times, expected %d", calls, test.calls)
			}
		})
	}
}
