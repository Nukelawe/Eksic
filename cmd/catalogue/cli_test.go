package main

import (
	"bytes"
	"testing"
	"strings"
	"errors"
	"fmt"
)

type cliTestCase struct {
	name      string
	args      []string
	exit      int
	stdout    bool // expect output on stdout?
	stderr    bool // expect output on stderr?
	num_calls int
	source    string
	archive   string
	err       error
}

func TestCLI(t *testing.T) {

	cases := []cliTestCase{
		{
			name:      "global_help_goes_to_stdout",
			args:      []string{"--help"},
			stdout:    true,
		},
		{
			name:      "reject_missing_subcommand",
			args:      []string{},
			stderr:    true,
			exit:      2,
		},
		{
			name:      "reject_unknown_subcommand_even_with_help",
			args:      []string{"caboom", "-h"},
			stderr:    true,
			exit:      2,
		},
	}

	runCLITests(t, cases)
}

func TestCLIIngest(t *testing.T) {

	cases := []cliTestCase{
		{
			name:      "ingest_with_explicit_archive_before_source",
			args:      []string{"ingest", "--archive", "/path/to/archive/", "source.txt"},
			archive:   "/path/to/archive/",
			source:    "source.txt",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "ingestion_failure_is_reported",
			args:      []string{"ingest", "--archive", "/path/to/archive/", "source.txt"},
			archive:   "/path/to/archive/",
			source:    "source.txt",
			err:       errors.New("Disk full"),
			num_calls: 1,
			stderr:    true,
			exit:      1,
		},
		{
			name:      "archive_value_can_look_like_an_option",
			args:      []string{"ingest", "source.txt", "--archive", "--archive"},
			archive:   "--archive",
			source:    "source.txt",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "ingest_uses_default_archive",
			args:      []string{"ingest", "source.txt"},
			archive:   default_archive_path,
			source:    "source.txt",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "reject_missing_source_with_archive",
			args:      []string{"ingest", "--archive", "/path/to/archive/"},
			exit:      2,
			stderr:    true,
		},
		{
			name:      "reject_missing_archive_value_before_source",
			args:      []string{"ingest", "--archive"},
			exit:      2,
			stderr:    true,
		},
		{
			name:      "reject_multiple_sources",
			args:      []string{"ingest", "source.txt", "second_source.txt"},
			stderr:    true,
			exit:      2,
		},
		{
			name:      "reject_missing_ingest_arguments",
			args:      []string{"ingest"},
			stderr:    true,
			exit:      2,
		},

		{
			name:      "ingest_help_goes_to_stdout",
			args:      []string{"ingest", "--help"},
			stdout:    true,
		},
		{
			name:      "ingest_help_after_source_goes_to_stdout",
			args:      []string{"ingest", "source.txt", "--help"},
			stdout:    true,
		},
		{
			name:      "ingest_short_help_after_source_goes_to_stdout",
			args:      []string{"ingest", "source.txt", "-h"},
			stdout:    true,
		},
		{
			name:      "ingest_with_explicit_archive_after_source",
			args:      []string{"ingest", "source.txt", "--archive", "store"},
			source:    "source.txt",
			archive:   "store",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "archive_equals_value_after_source",
			args:      []string{"ingest", "source.txt", "--archive=store"},
			source:    "source.txt",
			archive:   "store",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "archive_equals_value_before_source",
			args:      []string{"ingest", "--archive=store", "source.txt"},
			source:    "source.txt",
			archive:   "store",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "reject_missing_archive_value_after_source",
			args:      []string{"ingest", "source.txt", "--archive"},
			exit:      2,
			stderr:    true,
		},
		{
			name:      "reject_unknown_option_after_source",
			args:      []string{"ingest", "source.txt", "--unknown"},
			exit:      2,
			stderr:    true,
		},
		{
			name:      "help_token_as_archive_value_does_not_request_help",
			args:      []string{"ingest", "--archive", "--help", "source.txt"},
			source:    "source.txt",
			archive:   "--help",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "end_of_options_allows_dash_prefixed_source",
			args:      []string{"ingest", "--archive", "store", "--", "-photo.jpg"},
			source:    "-photo.jpg",
			archive:   "store",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "end_of_options_treats_help_as_source",
			args:      []string{"ingest", "--", "--help"},
			source:    "--help",
			archive:   default_archive_path,
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "reject_extra_source_after_end_of_options",
			args:      []string{"ingest", "source.txt", "--", "--help"},
			exit:      2,
			stderr:    true,
		},
		{
			name:      "reject_unknown_option_before_source",
			args:      []string{"ingest", "--unknown"},
			exit:      2,
			stderr:    true,
		},
		{
			name:      "single_dash_archive_with_separate_value",
			args:      []string{"ingest", "-archive", "store", "source.txt"},
			source:    "source.txt",
			archive:   "store",
			num_calls: 1,
			stdout:    true,
		},
		{
			name:      "single_dash_archive_equals_value_after_source",
			args:      []string{"ingest", "source.txt", "-archive=store"},
			source:    "source.txt",
			archive:   "store",
			num_calls: 1,
			stdout:    true,
		},
	}

	runCLITests(t, cases)
}

func runCLITests(t *testing.T, cases []cliTestCase) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			num_calls := 0
			var source, archive string
			ingest := func(s, a string) error {
				num_calls++
				source = s
				archive = a
				return test.err
			}

			exit := Run(test.args, &stdout, &stderr, ingest)
			command := fmt.Sprintf("catalogue %v", strings.Join(test.args, " "))
			if num_calls != test.num_calls {
				t.Errorf("%q:\n ingest was called %d times, expected %d",
					command, num_calls, test.num_calls)
			}
			if exit != test.exit {
				t.Errorf("%q:\ngot exit=%d, expected exit=%d",
					command, exit, test.exit)
			}
			if archive != test.archive || source != test.source {
				t.Errorf("%q:\ngot passed (%q,%q), expected (%q,%q)",
					command, source, archive, test.source, test.archive)
			}
			if stdout.Len() == 0 && test.stdout {
				t.Errorf("%q:\nstdout: expected an output, got none", command)
			} else if stdout.Len() > 0 && !test.stdout {
				t.Errorf("%q:\nstdout: expected no output, got %q", command, stdout.String())
			}
			if stderr.Len() == 0 && test.stderr {
				t.Errorf("%q:\nstderr: expected an error message, got none", command)
			} else if stderr.Len() > 0 && !test.stderr {
				t.Errorf("%q:\nstderr: expected no error message, got %q", command, stderr.String())
			}
			if test.err != nil && !strings.Contains(stderr.String(), test.err.Error()){
				t.Errorf("stderr: expected %q to contain substring %q",
					stderr.String(), test.err.Error())
			}
		})
	}
}
