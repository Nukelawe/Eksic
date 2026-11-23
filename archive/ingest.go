package archive

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// IngestResult identifies the newly stored or reused archived file.
type IngestResult struct {
	Path      string `json:"path"`                // Relative to the archive root.
	Duplicate bool   `json:"duplicate"`           // An existing archived file was reused.
	Recovered bool   `json:"recovered,omitempty"` // A missing database record was restored.
}

// Ingest checks for duplicates, stages the file, and records its storage metadata.
// Failures return a zero result.
// Classification metadata and symlink handling are not yet implemented.
func Ingest(
	sourcePath, archivePath, metadata string, symlink bool,
) (result IngestResult, err error) {
	// TODO: parse metadata

	// Validate filesystem inputs before opening a database transaction.
	sourcePath, err = filepath.Abs(sourcePath)
	if err != nil {
		return result, fmt.Errorf("resolving source path: %w", err)
	}
	source, sourceInfo, err := openRegularFile(sourcePath)
	if err != nil {
		return result, err
	}
	defer source.Close()
	archivePath, err = archiveDirectory(archivePath)
	if err != nil {
		return result, err
	}

	// An immediate transaction reserves the database writer before staging begins.
	dbPath := getDBPath(archivePath)
	db, err := openDatabase(dbPath, dbOpts{immediateTransactions: true})
	if err != nil {
		return result, fmt.Errorf("opening the database: %w", err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return result, fmt.Errorf("starting ingestion transaction: %w", err)
	}
	defer tx.Rollback()
	// TODO: validate metadata

	// Reuse an existing file before creating a staged copy.
	duplicate, sourceHash, err := findDuplicate(source, sourceInfo, tx, archivePath)
	if err != nil {
		return result, fmt.Errorf("checking for duplicates: %w", err)
	}
	if duplicate != nil {
		// TODO: apply post-ingestion source handling.
		return IngestResult{Path: duplicate.Path, Duplicate: true}, nil
	}

	// Collect file metadata and choose its storage directory.
	fileData := fileMetadata{
		Filename:     filepath.Base(source.Name()),
		ArchivalTime: time.Now().UTC(),
	}
	directory := filepath.FromSlash(fileData.ArchivalTime.Format("2006/01/02"))
	staged, createdDirs, err := stageFile(source, archivePath, directory)
	committed := false
	var createdPath string
	defer func() {
		remove := func(path, operation string) {
			if path == "" {
				return
			}
			removeErr := os.Remove(path)
			if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("%s: %w", operation, removeErr))
			}
		}
		if !committed {
			remove(createdPath, "removing published file")
		}
		remove(staged.Path, "removing staged file")
		if !committed {
			for _, dir := range slices.Backward(createdDirs) {
				remove(dir, "removing staging directory")
			}
		}
	}()
	if err != nil { return result, fmt.Errorf("staging file: %w", err) }

	// Validate independently obtained metadata before recording it.
	if err = checkUnchanged(source, sourceInfo); err != nil { return result, err }
	if staged.SizeBytes != sourceInfo.Size() {
		return result, errors.New("number of bytes copied differs from file size")
	}
	if sourceHash != "" && staged.Sha256 != sourceHash {
		return result, errors.New("source changed between duplicate checking and staging")
	}
	fileData.SizeBytes = staged.SizeBytes
	fileData.Sha256 = staged.Sha256
	fileData.Path = filepath.Join(directory, staged.Sha256)
	fileData.MimeType, err = detectMIME(staged.Path)
	if err != nil { return result, fmt.Errorf("detecting MIME type: %w", err) }

	// Record metadata, publish the file, then commit.
	if err = saveMetadata(fileData, tx); err != nil {
		return result, fmt.Errorf("writing to database: %w", err)
	}
	publishedPath := filepath.Join(archivePath, fileData.Path)
	created, err := publishFile(staged.Path, publishedPath)
	if err != nil {
		return result, fmt.Errorf("publishing file: %w", err)
	}
	if created {
		createdPath = publishedPath
	}
	if err = tx.Commit(); err != nil {
		return result, fmt.Errorf("committing transaction: %w", err)
	}

	committed = true
	return IngestResult{Path: fileData.Path, Duplicate: !created, Recovered: !created}, nil
}

// publishFile links the staged copy or reuses an existing file with identical bytes.
func publishFile(stagedPath, publishedPath string) (created bool, err error) {
	if err := os.Link(stagedPath, publishedPath); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrExist) {
		return false, err
	}

	info, err := os.Lstat(publishedPath)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%q must be a regular file", publishedPath)
	}
	published, _, err := openRegularFile(publishedPath)
	if err != nil {
		return false, err
	}
	defer published.Close()
	staged, _, err := openRegularFile(stagedPath)
	if err != nil {
		return false, err
	}
	defer staged.Close()
	equal, err := equalFiles(staged, published)
	if err != nil {
		return false, fmt.Errorf("comparing staged file with %q: %w", publishedPath, err)
	}
	if !equal {
		return false, fmt.Errorf("existing file %q differs in content", publishedPath)
	}
	return false, nil
}

// saveMetadata inserts file metadata using the caller's transaction.
func saveMetadata(data fileMetadata, tx *sql.Tx) error {
	_, err := tx.Exec(`
		INSERT INTO archive_files (
			path, filename, mime_type, size_bytes, archival_time, sha256, state
		) VALUES (?, ?, ?, ?, ?, ?, 'ready')
	`, data.Path, data.Filename, data.MimeType, data.SizeBytes,
		data.ArchivalTime.UTC().Format(time.RFC3339Nano), data.Sha256)
	if err != nil {
		return fmt.Errorf("inserting file metadata: %w", err)
	}
	return nil
}

// archiveDirectory returns the absolute path of an existing archive directory.
func archiveDirectory(archivePath string) (string, error) {
	if archivePath == "" {
		return "", errors.New("archive path is required")
	}
	path, err := filepath.Abs(archivePath)
	if err != nil {
		return "", fmt.Errorf("resolving archive path %q: %w", archivePath, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("archive must already exist: %w", err)
	}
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
// It returns a synced, closed temporary file's path, byte count, and checksum
// Returns a list of directories created during staging, in creation order.
// On failure the caller is responsible for cleaning up the created filesystem entries.
func stageFile(source *os.File, archivePath, directory string,
) (stagedFile, []string, error) {
	var data stagedFile
	var newDirs []string
	stagingDir := filepath.Join(archivePath, directory)
	directoryPath := archivePath
	for _, part := range strings.Split(filepath.ToSlash(directory), "/") {
		directoryPath = filepath.Join(directoryPath, part)
		err := os.Mkdir(directoryPath, 0755)
		if err == nil {
			newDirs = append(newDirs, directoryPath)
		} else if !errors.Is(err, os.ErrExist) {
			return data, newDirs, err
		}
	}

	staged, err := os.CreateTemp(stagingDir, ".filing-*")
	if err != nil { return data, newDirs, err }
	defer staged.Close()
	data.Path = staged.Name()

	data.Sha256, data.SizeBytes, err = copyAndHash(staged, source)
	if err != nil { return data, newDirs, err }
	if err := staged.Sync(); err != nil {
		return data, newDirs, fmt.Errorf("syncing staged file: %w", err)
	}
	if err := staged.Close(); err != nil { return data, newDirs, err }
	return data, newDirs, nil
}

// detectMIME uses the file command when available, otherwise Go's content sniffing.
func detectMIME(path string) (string, error) {
	if command, err := exec.LookPath("file"); err == nil {
		output, err := exec.Command(
			command, "--brief", "--mime-type", "--", path,
		).Output()
		if err != nil {
			return "", fmt.Errorf("running file command on %q: %w", path, err)
		}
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
	if err != nil {
		return "", fmt.Errorf("parsing MIME type %q: %w", path, err)
	}
	return value, nil
}

type duplicateFile struct {
	ID   int64  // Primary key in archive_files.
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
	if err != nil {
		return nil, "", fmt.Errorf("querying archived file sizes: %w", err)
	}
	if !sizeExists {
		return nil, "", nil
	}

	// Hash the source only when its size has a potential match.
	checksum, _, err := copyAndHash(io.Discard, source)
	if err != nil {
		return nil, "", fmt.Errorf("hashing source file: %w", err)
	}
	if err := checkUnchanged(source, sourceInfo); err != nil { return nil, "", err }
	var duplicate duplicateFile
	err = tx.QueryRow(`
		SELECT path, id FROM files WHERE sha256 = ?;
	`, checksum).Scan(&duplicate.Path, &duplicate.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// Retain the hash so ingestion can compare it with the staged copy.
		return nil, checksum, nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("querying archived files by SHA-256 checksum: %w", err)
	}

	// Verify the actual archived bytes rather than relying on the recorded hash.
	archived, _, err := openRegularFile(filepath.Join(archivePath, duplicate.Path))
	if err != nil {
		return nil, "", fmt.Errorf("opening archived duplicate: %w", err)
	}
	defer archived.Close()
	equal, err := equalFiles(source, archived)
	if err != nil {
		return nil, "", fmt.Errorf("comparing source with archived duplicate: %w", err)
	}
	if err := checkUnchanged(source, sourceInfo); err != nil { return nil, "", err }
	if !equal {
		return nil, "", fmt.Errorf(
			"%q has same sha256 checksum but differs in content", duplicate.Path)
	}
	return &duplicate, checksum, nil
}
