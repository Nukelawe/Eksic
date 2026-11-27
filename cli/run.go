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
	source, archivePath, metadata string, symlink bool, policy archive.PendingPolicy,
) (archive.IngestResult, error)
type searchFunc func(
	query, archivePath string, policy archive.PendingPolicy,
) (output string, warning, err error)
type initFunc func(archivePath string) error
type recoverFunc func(archivePath string) (warning, err error)

type subCommands struct {
	ingest  ingestFunc
	search  searchFunc
	init    initFunc
	recover recoverFunc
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
			ingest:  archive.IngestWithPendingPolicy,
			search:  archive.SearchWithPendingPolicy,
			init:    archive.Init,
			recover: archive.Recover,
		},
	}
	return runCLI(args, runtime)
}

func runCLI(args []string, runtime cliRuntime) int {
	usage :=
		"Usage: catalogue --archive directory command [options]\n" +
			"Commands: ingest, search, init, recover"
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
	case "recover":
		return runRecover(args[1:], *archivePath, runtime)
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
