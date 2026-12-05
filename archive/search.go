package archive

import "fmt"

const DefaultSearchPendingPolicy = PendingWarn

func Search(query, archivePath string) (string, error) {
	output, _, err := SearchWithPendingPolicy(query, archivePath, DefaultSearchPendingPolicy)
	return output, err
}

// SearchWithPendingPolicy checks for pending records using a read-only connection.
func SearchWithPendingPolicy(
	query, archivePath string, policy PendingPolicy,
) (output string, warning, err error) {
	root, err := archiveDirectory(archivePath)
	if err != nil {
		return "", nil, err
	}
	db, err := openDatabase(getDBPath(root), dbOpts{readOnly: true})
	if err != nil {
		return "", nil, fmt.Errorf("opening the database: %w", err)
	}
	defer db.Close()

	if policy == PendingIgnore {
		if err := db.Ping(); err != nil {
			return "", nil, fmt.Errorf("opening the database: %w", err)
		}
	}
	warning, err = checkPendingRecords(db, policy)
	if err != nil {
		return "", nil, err
	}
	return "Search is not implemented", warning, nil
}
