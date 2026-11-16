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
		errmsg  string
		outmsg  string
		result  string
		err     error
		calls   int
	}
	cases := []testCase{
		{
			name:    "Reject additional arguments",
			args:    []string{"argument"},
			archive: "/store",
			exit:    2,
			errmsg:  "Usage:",
		}, {
			name:   "Reject a missing archive",
			args:   []string{},
			exit:   2,
			errmsg: "An archive path is required",
		}, {
			name:   "Show help without an archive",
			args:   []string{"--help"},
			errmsg: "Usage:",
		}, {
			name:    "Announce failure",
			args:    []string{},
			archive: "/store",
			exit:    1,
			calls:   1,
			errmsg:  "permission denied",
			err:     errors.New("permission denied"),
		}, {
			name:    "Print output on success",
			args:    []string{},
			archive: "/store",
			calls:   1,
			result:  "success",
			outmsg:  `^success$`,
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
					init: func(archivePath string) (string, error) {
						calls++
						if archivePath != "/store" {
							t.Errorf("init args: %q", archivePath)
						}
						return test.result, test.err
					},
				},
			}
			exit := runInit(test.args, test.archive, runtime)
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			checkCLIOutput(t, &stdout, &stderr, test.outmsg, test.errmsg)
			if calls != test.calls {
				t.Errorf("init called %d times, expected %d", calls, test.calls)
			}
		})
	}
}
