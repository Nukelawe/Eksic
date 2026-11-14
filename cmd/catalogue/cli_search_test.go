package main

import (
	"bytes"
	"strings"
	"testing"
	"fmt"
)

func TestRunSearch(t *testing.T) {
	type testCase struct {
		name    string
		args    []string
		archive string
		exit    int
		message string
	}
	cases := []testCase{
		{
			name:    "Reject a missing query",
			archive: "/store",
			exit:    2,
			message: "Usage:",
		}, {
			name:    "Reject multiple queries",
			args:    []string{"holiday", "photos"},
			archive: "/store",
			exit:    2,
			message: "Usage:",
		}, {
			name:    "Reject a missing archive",
			args:    []string{"holiday"},
			exit:    2,
			message: "An archive path is required",
		}, {
			name:    "Show help without an archive",
			args:    []string{"--help"},
			message: "Usage:",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			runtime := cliRuntime{
				stdout: &stdout,
				stderr: &stderr,
				commands: subCommands{
					search: func(query, archive string) (string, error) {
						return "", fmt.Errorf("Search is not implemented")
					},
				},
			}
			exit := runSearch(test.args, test.archive, runtime)
			if exit != test.exit {
				t.Errorf("exit %d, expected %d", exit, test.exit)
			}
			checkCLIOutput(t, &stdout, &stderr, false, true)
			if !strings.Contains(stderr.String(), test.message) {
				t.Errorf("stderr %q does not contain %q",
					stderr.String(), test.message)
			}
		})
	}
}
