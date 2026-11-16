package main

import (
	"fmt"
)

func runSearch(args []string, archive string, runtime cliRuntime) int {
	usage := "Usage: catalogue --archive directory search query"
	flags := makeFlagSet("search", usage, runtime.stderr)

	if exit, stop := parseSubFlags(flags, args, archive); stop {
		return exit
	}

	if flags.NArg() != 1 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}
	query := flags.Arg(0)

	output, err := runtime.commands.search(query, archive)

	if err != nil {
		fmt.Fprintln(runtime.stderr, "Query failed:", err)
		return 1
	}
	fmt.Fprint(runtime.stdout, output)
	return 0
}
