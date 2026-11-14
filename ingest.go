package catalogue

import (
	"fmt"
)

// Ingest coordinates file storage. Catalogue persistence will be added here.
func Ingest(source, archive, metadata string, symlink bool) (string, error) {
	_, err := storeFile(source, archive)
	return "", err
}

func Search(query, archive string) (string, error) {
	return "", fmt.Errorf("Search is not implemented")
}
