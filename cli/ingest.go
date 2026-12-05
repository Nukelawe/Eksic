package cli

import (
	"eksic/archive"
	"encoding/json"
	"fmt"
)

func runIngest(args []string, archivePath string, runtime cliRuntime) int {
	usage :=
		"Usage: eksic --archive directory ingest " +
			"[--pending policy] [--metadata filename-or-stdin] [--symlink] file"
	flags := makeFlagSet("ingest", usage, runtime.stderr)
	pending := flags.String("pending", string(archive.DefaultIngestPendingPolicy),
		"pending record policy: ignore, warn, or block")
	symlink := flags.Bool("symlink", false,
		"replace the original file with an absolute symlink to its archived location")
	metadataFile := flags.String("metadata", "",
		"JSON metadata filename, or '-' to read stdin")

	if exit, stop := parseSubFlags(flags, args, archivePath); stop {
		return exit
	}

	policy, err := parsePendingPolicy(*pending)
	if err != nil {
		fmt.Fprintln(runtime.stderr, err)
		return 2
	}

	if flags.NArg() != 1 {
		fmt.Fprintln(runtime.stderr, usage)
		return 2
	}
	source := flags.Arg(0)

	data, err := readMetadata(*metadataFile, runtime.stdin, runtime.readFile)
	if err != nil {
		fmt.Fprintln(runtime.stderr, "Loading metadata:", err)
		return 1
	}
	metadata := string(data)

	result, err := runtime.commands.ingest(source, archivePath, metadata, *symlink, policy)
	if result.Warning != nil {
		fmt.Fprintln(runtime.stderr, "warning:", result.Warning)
	}
	if err != nil {
		fmt.Fprintln(runtime.stderr, "Ingesting file:", err)
		return 1
	}
	if err := json.NewEncoder(runtime.stdout).Encode(result); err != nil {
		fmt.Fprintln(runtime.stderr,
			"Writing the result after successful ingestion:", err)
		return 1
	}
	return 0
}
