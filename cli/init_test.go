package cli

import (
	"bytes"
	"errors"
	"testing"
)

func TestRunInit(t *testing.T) {
	type testCase struct {
		name    string
		args    []string
		archive string
		exit    int
		stderr  string
		err     error
		calls   int
	}
	cases := []testCase{
		{
			name:    "Reject additional arguments",
			args:    []string{"argument"},
			archive: "/store",
			exit:    2,
			stderr:  "Usage:",
		}, {
			name:   "Reject a missing archive",
			args:   []string{},
			exit:   2,
			stderr: "An archive path is required",
		}, {
			name:   "Show help without an archive",
			args:   []string{"--help"},
			stderr: "Usage:",
		}, {
			name:    "Announce failure",
			args:    []string{},
			archive: "/store",
			exit:    1,
			calls:   1,
			stderr:  "permission denied",
			err:     errors.New("permission denied"),
		}, {
			name:    "Initialize the archive successfully",
			args:    []string{},
			archive: "/store",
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
					init: func(archivePath string) error {
						calls++
						if archivePath != "/store" {
							t.Errorf("init args: %q", archivePath)
						}
						return test.err
					},
				},
			}
			exit := runInit(test.args, test.archive, runtime)
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			checkCLIOutput(t, &stdout, &stderr, "", test.stderr)
			if calls != test.calls {
				t.Errorf("init called %d times, expected %d", calls, test.calls)
			}
		})
	}
}
