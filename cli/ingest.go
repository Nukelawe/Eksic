package cli

import "fmt"

func runIngest(args []string, archivePath string, runtime cliRuntime) int {
	usage :=
		"Usage: catalogue --archive directory ingest " +
			"[--metadata filename-or-stdin] [--symlink] file"
	flags := makeFlagSet("ingest", usage, runtime.stderr)
	symlink := flags.Bool("symlink", false,
		"replace the original file with an absolute symlink to its archived location")
	metadataFile := flags.String("metadata", "",
		"JSON metadata filename, or '-' to read stdin")

	if exit, stop := parseSubFlags(flags, args, archivePath); stop {
		return exit
	}

	if flags.NArg() != 1 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}
	source := flags.Arg(0)

	data, err := readMetadata(*metadataFile, runtime.stdin, runtime.readFile)
	if err != nil {
		fmt.Fprintln(runtime.stderr, "Invalid metadata:", err)
		return 1
	}
	metadata := string(data)

	result, err := runtime.commands.ingest(source, archivePath, metadata, *symlink)
	if err != nil {
		fmt.Fprintln(runtime.stderr, "Ingestion failed:", err)
		return 1
	}
	if result != "" {
		fmt.Fprint(runtime.stdout, result)
	}
	return 0
}
