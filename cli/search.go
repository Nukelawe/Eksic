package cli

import "fmt"

func runSearch(args []string, archivePath string, runtime cliRuntime) int {
	usage := "Usage: catalogue --archive directory search query"
	flags := makeFlagSet("search", usage, runtime.stderr)

	if exit, stop := parseSubFlags(flags, args, archivePath); stop {
		return exit
	}

	if flags.NArg() != 1 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}
	query := flags.Arg(0)

	output, err := runtime.commands.search(query, archivePath)
	if err != nil {
		fmt.Fprintln(runtime.stderr, "Running search query:", err)
		return 1
	}
	if _, err := fmt.Fprint(runtime.stdout, output); err != nil {
		fmt.Fprintln(runtime.stderr, "Writing search results:", err)
		return 1
	}
	return 0
}
