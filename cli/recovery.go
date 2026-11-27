package cli

import "fmt"

func runRecover(args []string, archivePath string, runtime cliRuntime) int {
	const usage = "Usage: catalogue --archive directory recover"
	flags := makeFlagSet("recover", usage, runtime.stderr)
	if exit, stop := parseSubFlags(flags, args, archivePath); stop {
		return exit
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}

	warning, err := runtime.commands.recover(archivePath)
	if warning != nil {
		fmt.Fprintln(runtime.stderr, "warning:", warning)
	}
	if err != nil {
		fmt.Fprintln(runtime.stderr, "recovering archive:", err)
		return 1
	}
	return 0
}
