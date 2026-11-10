package catalogue

// Ingest coordinates file storage. Catalogue persistence will be added here.
func Ingest(source, archive string) error {
	_, err := storeFile(source, archive)
	return err
}
