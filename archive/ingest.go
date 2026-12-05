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
	Warning   error  `json:"-"`                   // Errors removing staging paths.
}

type ingestState int
const (
	ingestUncommitted ingestState = iota
	ingestPending
	ingestReady
)

const DefaultIngestPendingPolicy = PendingWarn

// Ingest checks for duplicates, stages the file, and records its storage metadata.
// A failed ingestion returns an error and no archive path.
// Pending records and staging cleanup failures are reported in Warning.
// Classification metadata and symlink handling are not yet implemented.
func Ingest(
	sourcePath, archivePath, metadata string, symlink bool,
) (IngestResult, error) {
	return IngestWithPendingPolicy(sourcePath, archivePath, metadata, symlink,
	DefaultIngestPendingPolicy)
}

// IngestWithPendingPolicy archives a file using the requested pending-record policy.
func IngestWithPendingPolicy(
	sourcePath, archivePath, metadata string, symlink bool, policy PendingPolicy,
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

	lock, err := lockArchive(archivePath)
	if err != nil {
		return result, err
	}
	defer lock.Close()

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
	warning, err := checkPendingRecords(tx, policy)
	if err != nil {
		return result, err
	}
	if warning != nil {
		defer func() { result.Warning = errors.Join(warning, result.Warning) }()
	}
	// TODO: validate metadata

	// Reuse an existing file before creating a staged copy.
	duplicate, sourceHash, err := findDuplicate(source, sourceInfo, tx, archivePath)
	if err != nil {
		return result, fmt.Errorf("checking for duplicates: %w", err)
	}
	if duplicate != nil {
		return IngestResult{Path: duplicate.Path, Duplicate: true}, nil
	}

	// Collect file metadata and choose its storage directory.
	fileData := fileMetadata{
		Filename:     filepath.Base(source.Name()),
		ArchivalTime: time.Now().UTC(),
	}
	directory := filepath.FromSlash(fileData.ArchivalTime.Format("2006/01/02"))
	staged, createdDirs, err := stageFile(source, archivePath, directory)
	state := ingestUncommitted
	defer func() {
		// Preserve the staged copy for recovery while the committed row is pending.
		if state == ingestPending {
			return
		}
		remove := func(path, operation string) {
			if path == "" {
				return
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				result.Warning = errors.Join(result.Warning, fmt.Errorf("%s: %w", operation, err))
			}
		}
		remove(staged.Path, "removing staged file")
		if state == ingestUncommitted {
			for _, dir := range slices.Backward(createdDirs) {
				remove(dir, "removing staging directory")
			}
		}
	}()
	if err != nil {
		return result, fmt.Errorf("staging file: %w", err)
	}

	// Validate independently obtained metadata before recording it.
	if err = checkUnchanged(source, sourceInfo); err != nil { return result, err }
	if staged.SizeBytes != sourceInfo.Size() {
		return result, errors.New("number of bytes copied differs from file size")
	}
	if sourceHash != "" && staged.Sha256 != sourceHash {
		return result, errors.New("source changed between duplicate checking and staging")
	}
	if err := verifyFileContent(staged.Path, staged.Sha256, staged.SizeBytes); err != nil {
		return result, fmt.Errorf("verifying staged file: %w", err)
	}
	fileData.SizeBytes = staged.SizeBytes
	fileData.Sha256 = staged.Sha256
	fileData.Path = filepath.Join(directory, staged.Sha256)
	fileData.MimeType, err = detectMIME(staged.Path)
	if err != nil { return result, fmt.Errorf("detecting MIME type: %w", err) }

	stagingPath := filepath.Join(directory, filepath.Base(staged.Path))
	var checksumPending bool
	err = tx.QueryRow(`
		SELECT EXISTS (
			SELECT 1 FROM archive_files WHERE sha256 = ? AND state = 'pending'
		)
	`, fileData.Sha256).Scan(&checksumPending)
	if err != nil {
		return result, fmt.Errorf("checking for a pending checksum: %w", err)
	}
	if checksumPending {
		return result, errors.New(
			"source checksum is reserved by a pending record; run eksic recover",
		)
	}
	if err := insertPendingFile(fileData, stagingPath, tx); err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, fmt.Errorf("committing transaction for pending file: %w", err)
	}
	state = ingestPending

	publishedPath := filepath.Join(archivePath, fileData.Path)
	created, err := publishFile(staged.Path, publishedPath)
	if err != nil {
		return result, fmt.Errorf("publishing file: %w", err)
	}
	if err := markFileReady(db, fileData.Path, stagingPath); err != nil {
		return result, err
	}

	state = ingestReady
	return IngestResult{Path: fileData.Path, Duplicate: !created, Recovered: !created}, nil
}

// publishFile makes the final path durable, linking the staged copy or reusing
// an existing file with identical bytes.
func publishFile(stagedPath, publishedPath string) (bool, error) {
	linkErr := os.Link(stagedPath, publishedPath)
	if errors.Is(linkErr, os.ErrExist) {
		if err := verifyPublishedFile(stagedPath, publishedPath); err != nil {
			return false, err
		}
	} else if linkErr != nil {
		return false, linkErr
	}

	return linkErr == nil, syncPublishedFile(publishedPath)
}

func verifyPublishedFile(stagedPath, publishedPath string) error {
	info, err := os.Lstat(publishedPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%q must be a regular file", publishedPath)
	}
	published, _, err := openRegularFile(publishedPath)
	if err != nil {
		return err
	}
	defer published.Close()
	staged, _, err := openRegularFile(stagedPath)
	if err != nil {
		return err
	}
	defer staged.Close()
	equal, err := equalFiles(staged, published)
	if err != nil {
		return fmt.Errorf("comparing staged file with %q: %w", publishedPath, err)
	}
	if !equal {
		return fmt.Errorf("existing file %q differs in content", publishedPath)
	}
	return nil
}

func insertPendingFile(data fileMetadata, stagingPath string, tx *sql.Tx) error {
	insert, err := tx.Exec(`
		INSERT INTO archive_files (
			path, filename, mime_type, size_bytes,
			archival_time, sha256,
			state, staging_path
		) VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)
	`, data.Path, data.Filename, data.MimeType, data.SizeBytes,
		data.ArchivalTime.UTC().Format(time.RFC3339Nano), data.Sha256, stagingPath)
	if err != nil {
		return fmt.Errorf("inserting pending file metadata: %w", err)
	}
	inserted, err := insert.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking file metadata insert: %w", err)
	}
	if inserted != 1 {
		return fmt.Errorf("file metadata for %q was not inserted", data.Path)
	}
	return nil
}

func markFileReady(db *sql.DB, path, stagingPath string) error {
	update, err := db.Exec(`
		UPDATE archive_files SET state = 'ready', staging_path = NULL
		WHERE path = ? AND state = 'pending' AND staging_path = ?
	`, path, stagingPath)
	if err != nil {
		return fmt.Errorf("marking archived file ready: %w", err)
	}
	updated, err := update.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking ready file update: %w", err)
	}
	if updated != 1 {
		return fmt.Errorf("pending record for %q was not marked ready", path)
	}

	return nil
}

func syncPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("opening %q for sync: %w", path, err)
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return fmt.Errorf("syncing %q: %w", path, err)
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

const stagingPrefix = ".staging-"

// stageFile copies source into directory relative to an existing archive root.
// It returns a durable temporary file's path, byte count, and checksum.
// Returns a list of directories created during staging, in creation order.
// On failure the caller is responsible for cleaning up the created filesystem entries.
func stageFile(source *os.File, archivePath, directory string,
) (stagedFile, []string, error) {
	var data stagedFile
	if !filepath.IsLocal(directory) {
		return data, nil, errors.New("staging directory must be archive-relative")
	}
	var newDirs []string
	stagingDir := filepath.Clean(archivePath)
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(directory)), "/") {
		parent := stagingDir
		stagingDir = filepath.Join(parent, part)
		err := os.Mkdir(stagingDir, 0755)
		if err == nil {
			newDirs = append(newDirs, stagingDir)
		} else if !errors.Is(err, os.ErrExist) {
			return data, newDirs, err
		} else if err := rejectArchiveSymlink(stagingDir); err != nil {
			return data, newDirs, err
		}
		// An interrupted ingestion may have left an existing entry unsynced.
		if err := syncPath(parent); err != nil {
			return data, newDirs, err
		}
	}

	staged, err := os.CreateTemp(stagingDir, stagingPrefix+"*")
	if err != nil {
		return data, newDirs, err
	}
	defer staged.Close()
	data.Path = staged.Name()

	data.Sha256, data.SizeBytes, err = copyAndHash(staged, source)
	if err != nil {
		return data, newDirs, err
	}
	if err := staged.Sync(); err != nil {
		return data, newDirs, fmt.Errorf("syncing staged file: %w", err)
	}
	if err := staged.Close(); err != nil {
		return data, newDirs, err
	}
	if err := syncPath(stagingDir); err != nil {
		return data, newDirs, err
	}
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
	if !filepath.IsLocal(duplicate.Path) {
		return nil, "", fmt.Errorf(
			"archived path %q must be archive-relative", duplicate.Path,
		)
	}
	for path := filepath.Clean(duplicate.Path); path != "."; path = filepath.Dir(path) {
		if err := rejectArchiveSymlink(filepath.Join(archivePath, path)); err != nil {
			return nil, "", fmt.Errorf("opening archived duplicate: %w", err)
		}
	}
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
