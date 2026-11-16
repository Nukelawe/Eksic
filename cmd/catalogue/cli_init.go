package main

import (
	"fmt"
)

func runInit(args []string, archive string, runtime cliRuntime) int {
	usage :=
		"Usage: catalogue --archive directory init"
	flags := makeFlagSet("init", usage, runtime.stderr)

	if exit, stop := parseSubFlags(flags, args, archive); stop {
		return exit
	}

	if flags.NArg() != 0 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}

	output, err := runtime.commands.init(archive)

	if err != nil {
		fmt.Fprintln(runtime.stderr, "Failed to initialize the database:", err)
		return 1
	}
	fmt.Fprint(runtime.stdout, output)
	return 0
}
