package archive

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// fileMetadata contains the storage metadata recorded for an archived file.
type fileMetadata struct {
	Filename     string    `json:"filename"`
	Path         string    `json:"path"`
	ArchivalTime time.Time `json:"archival_time"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	Sha256       string    `json:"sha256"`
}

// Ingest checks for duplicates, stages the file, and records its storage metadata.
// Classification metadata and symlink handling are not yet implemented.
func Ingest(sourcePath, archivePath, metadata string, symlink bool) (string, error) {
	// TODO: parse metadata

	// Validate filesystem inputs before opening a database transaction.
	sourcePath, err := filepath.Abs(sourcePath)
	if err != nil { return "", err }
	source, sourceInfo, err := openRegularFile(sourcePath)
	if err != nil { return "", err }
	defer source.Close()
	archivePath, err = archiveDirectory(archivePath)
	if err != nil { return "", err }

	// An immediate transaction reserves the database writer before staging begins.
	dbPath := getDBPath(archivePath)
	db, err := openDatabase(dbPath, dbOpts{immediateTransactions: true})
	if err != nil { return "", fmt.Errorf("opening the database: %w", err) }
	defer db.Close()
	tx, err := db.Begin()
	if err != nil { return "", fmt.Errorf("starting a transaction: %w", err) }
	defer tx.Rollback()
	// TODO: validate metadata

	// Reuse an existing file before creating a staged copy.
	duplicate, sourceHash, err := findDuplicate(source, sourceInfo, tx, archivePath)
	if err != nil { return "", fmt.Errorf("check for duplicates: %w", err) }
	if duplicate != nil {
		// TODO: apply post-ingestion source handling.
		return fmt.Sprintf("already archived: %q", duplicate.Path), nil
	}

	// Collect file metadata and choose its storage directory.
	fileData := fileMetadata{
		Filename:     filepath.Base(source.Name()),
		ArchivalTime: time.Now().UTC(),
	}
	directory := filepath.FromSlash(fileData.ArchivalTime.Format("2006/01/02"))
	staged, err := stageFile(source, archivePath, directory)
	if err != nil { return "", fmt.Errorf("staging file: %w", err) }
	defer os.Remove(staged.Path)

	// Validate independently obtained metadata before recording it.
	if err := checkUnchanged(source, sourceInfo); err != nil { return "", err }
	if staged.SizeBytes != sourceInfo.Size() {
		return "", errors.New("number of bytes copied differs from file size")
	}
	if sourceHash != "" && staged.Sha256 != sourceHash {
		return "", errors.New("source changed between duplicate checking and staging")
	}
	fileData.SizeBytes = staged.SizeBytes
	fileData.Sha256 = staged.Sha256
	fileData.Path = filepath.Join(directory, staged.Sha256)
	fileData.MimeType, err = detectMIME(staged.Path)
	if err != nil { return "", fmt.Errorf("detect MIME type: %w", err) }

	// Record metadata, publish the file, then commit.
	if err := saveMetadata(fileData, tx); err != nil {
		return "", fmt.Errorf("writing to database: %w", err)
	}
	publishedPath := filepath.Join(archivePath, fileData.Path)
	if err := os.Link(staged.Path, publishedPath); err != nil {
		return "", fmt.Errorf("publishing file: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("committing transaction: %w", err)
	}

	fileDataJSON, err := json.MarshalIndent(fileData, "", "\t")
	if err != nil { return "", err }

	return string(fileDataJSON), nil
}

// saveMetadata inserts file metadata using the caller's transaction.
func saveMetadata(data fileMetadata, tx *sql.Tx) error {
	_, err := tx.Exec(`
		INSERT INTO files (
			path, filename, mime_type, size_bytes, archival_time, sha256
		) VALUES (?, ?, ?, ?, ?, ?)
	`, data.Path, data.Filename, data.MimeType, data.SizeBytes,
		data.ArchivalTime.UTC().Format(time.RFC3339Nano), data.Sha256)
	if err != nil { return fmt.Errorf("insert file metadata: %w", err) }
	return nil
}

// archiveDirectory returns the absolute path of an existing archive directory.
func archiveDirectory(archivePath string) (string, error) {
	if archivePath == "" {
		return "", errors.New("archive path is required")
	}
	path, err := filepath.Abs(archivePath)
	if err != nil { return "", err }
	info, err := os.Stat(path)
	if err != nil { return "", fmt.Errorf("archive must already exist: %w", err) }
	if !info.IsDir() {
		return "", errors.New("archive path must be a directory")
	}
	return path, nil
}

// stagedFile describes the temporary copy, not the final catalogue record.
type stagedFile struct {
	Path      string
	SizeBytes int64
	Sha256    string
}

// stageFile copies source into directory relative to an existing archive root.
// It returns a synced, closed temporary file's path, byte count, and checksum.
// On failure, it removes its temporary file and newly created empty directories.
// On success, the caller owns cleanup. The caller retains the open regular source.
func stageFile(source *os.File, archivePath, directory string) (stagedFile, error) {
	var data stagedFile
	stagingDir := filepath.Join(archivePath, directory)
	success := false
	directoryPath := archivePath
	for _, part := range strings.Split(filepath.ToSlash(directory), "/") {
		directoryPath = filepath.Join(directoryPath, part)
		err := os.Mkdir(directoryPath, 0755)
		if err == nil {
			// Remove only directories created here, and only if they remain empty.
			defer func(path string) {
				if !success { os.Remove(path) }
			}(directoryPath)
		} else if !errors.Is(err, os.ErrExist) {
			return data, err
		}
	}

	staged, err := os.CreateTemp(stagingDir, ".filing-*")
	if err != nil { return data, err }
	// Registered last so the temporary file is removed before its directories.
	defer func() {
		staged.Close()
		if !success { os.Remove(staged.Name()) }
	}()

	data.Sha256, data.SizeBytes, err = copyAndHash(staged, source)
	if err != nil { return data, err }
	if err := staged.Sync(); err != nil { return data, err }
	if err := staged.Close(); err != nil { return data, err }
	data.Path = staged.Name()
	success = true
	return data, nil
}

// detectMIME uses the file command when available, otherwise Go's content sniffing.
func detectMIME(path string) (string, error) {
	if command, err := exec.LookPath("file"); err == nil {
		output, err := exec.Command(
			command, "--brief", "--mime-type", "--", path,
		).Output()
		if err != nil { return "", err }
		if value := strings.TrimSpace(string(output)); value != "" {
			return value, nil
		}
	}
	file, err := os.Open(path)
	if err != nil { return "", err }
	defer file.Close()
	buffer := make([]byte, 512)
	bytesRead, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		return "", err
	}
	value, _, err := mime.ParseMediaType(http.DetectContentType(buffer[:bytesRead]))
	return value, err
}

type duplicateFile struct {
	ID   int64  // Primary key in the files table.
	Path string // Relative to the archive root.
}

// findDuplicate returns a byte-verified record (nil if absent) and any computed hash.
// It borrows source and tx and changes the source's read position.
// sourceInfo is the source's earlier stat; stored paths are relative to archivePath.
func findDuplicate(
	source *os.File, sourceInfo os.FileInfo, tx *sql.Tx, archivePath string,
) (*duplicateFile, string, error) {
	// Skip hashing when no archived file has the same size.
	var sizeExists bool
	err := tx.QueryRow(`
		SELECT EXISTS (
			SELECT 1 FROM files WHERE size_bytes = ?
		);`, sourceInfo.Size()).Scan(&sizeExists)
	if err != nil { return nil, "", fmt.Errorf("query filesize: %w", err) }
	if !sizeExists {
		return nil, "", nil
	}

	// Hash the source only when its size has a potential match.
	checksum, _, err := copyAndHash(io.Discard, source)
	if err != nil { return nil, "", fmt.Errorf("hash source: %w", err) }
	if err := checkUnchanged(source, sourceInfo); err != nil { return nil, "", err }
	var duplicate duplicateFile
	err = tx.QueryRow(`
		SELECT path, id FROM files WHERE sha256 = ?;
	`, checksum).Scan(&duplicate.Path, &duplicate.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// Retain the hash so ingestion can compare it with the staged copy.
		return nil, checksum, nil
	}
	if err != nil { return nil, "", fmt.Errorf("query sha256 checksum: %w", err) }

	// Verify the actual archived bytes rather than relying on the recorded hash.
	archived, _, err := openRegularFile(filepath.Join(archivePath, duplicate.Path))
	if err != nil { return nil, "", err }
	defer archived.Close()
	equal, err := equalFiles(source, archived)
	if err != nil { return nil, "", err }
	if err := checkUnchanged(source, sourceInfo); err != nil { return nil, "", err }
	if !equal {
		return nil, "", fmt.Errorf(
			"%q has same sha256 checksum but differs in content", duplicate.Path)
	}
	return &duplicate, checksum, nil
}
