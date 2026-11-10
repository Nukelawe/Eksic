package main

import (
	"bytes"
	"catalogue"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

type ingestFunc func(source, archive string) error
func RunCLI(args []string, stdout, stderr io.Writer) int {
	return Run(args, stdout, stderr, catalogue.Ingest)
}

const default_archive_path = "archive"

func Run(args []string,
	stdout, stderr io.Writer,
	ingest ingestFunc) int {
		usage := func(w io.Writer) {
			fmt.Fprintln(w, "Usage: catalogue ingest [--archive directory] file")
		}
		if len(args) == 0 { usage(stderr); return 2 }
		if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
			usage(stdout)
			return 0
		}
		if args[0] != "ingest" {
			fmt.Fprintf(stderr, "Unknown subcommand: %s\n", args[0])
			usage(stderr)
			return 2
		}
		flags := flag.NewFlagSet("ingest", flag.ContinueOnError)
		var diagnostics bytes.Buffer
		flags.SetOutput(&diagnostics)
		archive := flags.String("archive", default_archive_path,
			"existing archive directory path")
		flags.Usage = func() { usage(flags.Output()); flags.PrintDefaults() }
		if err := flags.Parse(interspersedArgs(flags, args[1:])); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(stdout, diagnostics.String())
				return 0
			}
			fmt.Fprint(stderr, diagnostics.String())
			return 2
		}
		if flags.NArg() != 1 { usage(stderr); return 2 }
		err := ingest(flags.Arg(0), *archive)
		if err != nil {
			fmt.Fprintln(stderr, "Filing failed:", err); return 1
		}
		fmt.Fprintln(stdout, "Filing succeeeded")
		return 0
}

// interspersedArgs puts options before positional arguments for flag.Parse.
// Option values stay with their options, even when the value starts with "-".
func interspersedArgs(flags *flag.FlagSet, args []string) []string {
	var options, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		options = append(options, arg)
		name := strings.TrimPrefix(arg, "-")
		name = strings.TrimPrefix(name, "-")
		if strings.Contains(name, "=") { continue }
		option := flags.Lookup(name)
		if option == nil { continue }
		boolean, ok := option.Value.(interface{ IsBoolFlag() bool })
		if ok && boolean.IsBoolFlag() { continue }
		// Leave a missing value at the end so flag.Parse reports it.
		if i+1 == len(args) { return options }
		i++
		options = append(options, args[i])
	}
	options = append(options, "--")
	return append(options, positional...)
}
