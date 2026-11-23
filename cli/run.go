package cli

import (
	"catalogue/archive"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

type ingestFunc func(
	source, archivePath, metadata string, symlink bool,
) (archive.IngestResult, error)
type searchFunc func(query, archivePath string) (string, error)
type initFunc func(archivePath string) error

type subCommands struct {
	ingest ingestFunc
	search searchFunc
	init   initFunc
}

type cliRuntime struct {
	stdin    io.Reader
	stdout   io.Writer
	stderr   io.Writer
	readFile fileReader
	commands subCommands
}

// Run executes the CLI with the supplied arguments and returns its exit status.
func Run(args []string) int {
	runtime := cliRuntime{
		stdin:    os.Stdin,
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		readFile: os.ReadFile,
		commands: subCommands{
			ingest: archive.Ingest,
			search: archive.Search,
			init:   archive.Init,
		},
	}
	return runCLI(args, runtime)
}

func runCLI(args []string, runtime cliRuntime) int {
	usage :=
		"Usage: catalogue --archive directory command [options]\n" +
			"Commands: ingest, search, init"
	flags := makeFlagSet("catalogue", usage, runtime.stderr)
	archivePath := flags.String("archive", "",
		"archive directory path; must already exist")

	if exit, stop := parseFlags(flags, args); stop {
		return exit
	}

	args = flags.Args()
	if len(args) == 0 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}
	switch args[0] {
	case "ingest":
		return runIngest(args[1:], *archivePath, runtime)
	case "search":
		return runSearch(args[1:], *archivePath, runtime)
	case "init":
		return runInit(args[1:], *archivePath, runtime)
	default:
		fmt.Fprintf(runtime.stderr, "Unknown subcommand: %s\n", args[0])
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}
}

func makeFlagSet(name, usage string, output io.Writer) *flag.FlagSet {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(output)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), usage)
		flags.PrintDefaults()
	}
	return flags
}

func parseFlags(flags *flag.FlagSet, args []string) (exit int, stop bool) {
	err := flags.Parse(args)
	if err == nil {
		return 0, false
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0, true
	}
	return 2, true
}

// Parse help before requiring an archive, so each subcommand can explain its usage.
func parseSubFlags(
	flags *flag.FlagSet, args []string, archivePath string,
) (exit int, stop bool) {
	if exit, stop := parseFlags(flags, args); stop {
		return exit, true
	}
	if archivePath == "" {
		fmt.Fprintln(flags.Output(),
			"An archive path is required: specify --archive before the subcommand")
		return 2, true
	}
	return 0, false
}
