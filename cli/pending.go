package cli

import (
	"eksic/archive"
	"errors"
)

func parsePendingPolicy(value string) (archive.PendingPolicy, error) {
	policy := archive.PendingPolicy(value)
	switch policy {
	case archive.PendingIgnore, archive.PendingWarn, archive.PendingBlock:
		return policy, nil
	default:
		return "", errors.New("--pending must be ignore, warn, or block")
	}
}
