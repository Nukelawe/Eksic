package archive

import (
	"database/sql"
	"errors"
	"fmt"
)

// PendingPolicy controls how a command responds to pending archive records.
type PendingPolicy string

const (
	PendingWarn   PendingPolicy = "warn" // command succeeds with a warning
	PendingIgnore PendingPolicy = "ignore" // command succeeds with no error
	PendingBlock  PendingPolicy = "block" // command fails with an error
)

var errPendingFiles = errors.New("archive has pending records; run eksic recover")

type pendingQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func checkPendingRecords(db pendingQuerier, policy PendingPolicy) (warning, err error) {
	if policy == PendingIgnore {
		return nil, nil
	}
	var hasPending bool
	err = db.QueryRow(`
		SELECT EXISTS (SELECT 1 FROM archive_files WHERE state = 'pending')
	`).Scan(&hasPending)
	if err != nil {
		return nil, fmt.Errorf("checking for pending records: %w", err)
	}
	if !hasPending {
		return nil, nil
	}
	if policy == PendingBlock {
		return nil, errPendingFiles
	}
	return errPendingFiles, nil
}
