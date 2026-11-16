package catalogue

// Ingest coordinates file storage. Catalogue persistence will be added here.
func Ingest(source, archive, metadata string, symlink bool) (string, error) {
	_, err := storeFile(source, archive)
	return "", err
}

func Search(query, archive string) (string, error) {
	return "Search is not implemented", nil
}

func Init(archive string) (string, error) {
	return "Init is not implemented", nil
}
