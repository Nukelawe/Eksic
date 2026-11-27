package cli

import (
	"catalogue/archive"
	"errors"
	"flag"
)

func addPendingFlag(flags *flag.FlagSet) *string {
	return flags.String("pending", string(archive.PendingWarn),
		"pending record policy: ignore, warn, or block")
}

func parsePendingPolicy(value string) (archive.PendingPolicy, error) {
	policy := archive.PendingPolicy(value)
	switch policy {
	case archive.PendingIgnore, archive.PendingWarn, archive.PendingBlock:
		return policy, nil
	default:
		return "", errors.New("--pending must be ignore, warn, or block")
	}
}
