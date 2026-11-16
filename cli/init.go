package cli

import (
	"fmt"
)

func runInit(args []string, archivePath string, runtime cliRuntime) int {
	usage :=
		"Usage: catalogue --archive directory init"
	flags := makeFlagSet("init", usage, runtime.stderr)

	if exit, stop := parseSubFlags(flags, args, archivePath); stop {
		return exit
	}

	if flags.NArg() != 0 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}

	output, err := runtime.commands.init(archivePath)

	if err != nil {
		fmt.Fprintln(runtime.stderr, "Failed to initialize the database:", err)
		return 1
	}
	fmt.Fprint(runtime.stdout, output)
	return 0
}
