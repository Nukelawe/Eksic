package archive

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Lock the archive directory across both database commits and publication.
func lockArchive(path string) (*os.File, error) {
	directory, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening archive for locking: %w", err)
	}
	for {
		err = syscall.Flock(int(directory.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		directory.Close()
		return nil, fmt.Errorf("locking archive: %w", err)
	}
	return directory, nil
}

// Recover verifies and resolves pending files in an existing archive.
func Recover(archivePath string) (warning, err error) {
	root, err := archiveDirectory(archivePath)
	if err != nil {
		return nil, err
	}
	lock, err := lockArchive(root)
	if err != nil {
		return nil, err
	}
	defer lock.Close()

	db, err := openDatabase(getDBPath(root), dbOpts{})
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	defer db.Close()
	return recoverPendingFiles(db, root)
}

type pendingFile struct {
	path, stagingPath, checksum string
	size                        int64
}

// recoverPendingFiles runs under the archive lock. A warning reports cleanup of
// a recovered file. An error stops recovery at the affected record.
func recoverPendingFiles(db *sql.DB, root string) (warning, err error) {
	rows, err := db.Query(`
		SELECT path, staging_path, sha256, size_bytes
		FROM archive_files WHERE state = 'pending' ORDER BY id
	`)
	if err != nil {
		return nil, fmt.Errorf("querying pending files: %w", err)
	}
	defer rows.Close()
	var pending []pendingFile
	for rows.Next() {
		var record pendingFile
		if err := rows.Scan(&record.path, &record.stagingPath,
			&record.checksum, &record.size); err != nil {
			return nil, fmt.Errorf("reading pending file metadata: %w", err)
		}
		pending = append(pending, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading pending files: %w", err)
	}

	for _, record := range pending {
		cleanupWarning, err := recoverPendingFile(db, root, record)
		warning = errors.Join(warning, cleanupWarning)
		if err != nil {
			return warning, fmt.Errorf("recovering pending file %q: %w", record.path, err)
		}
	}
	return warning, nil
}

func recoverPendingFile(db *sql.DB, root string, record pendingFile) (error, error) {
	if !filepath.IsLocal(record.path) || !filepath.IsLocal(record.stagingPath) ||
		filepath.Dir(record.path) != filepath.Dir(record.stagingPath) ||
		filepath.Base(record.path) != record.checksum ||
		!strings.HasPrefix(filepath.Base(record.stagingPath), stagingPrefix) {
		return nil, fmt.Errorf("invalid published or staging path %q", record.stagingPath)
	}
	published := filepath.Join(root, record.path)
	staged := filepath.Join(root, record.stagingPath)
	hasPublished, err := verifyPendingCopy(root, record.path, record)
	if err != nil {
		return nil, err
	}
	hasStaged, err := verifyPendingCopy(root, record.stagingPath, record)
	if err != nil {
		return nil, err
	}

	switch {
	case hasPublished:
		if err := syncPublishedFile(published); err != nil {
			return nil, err
		}
	case hasStaged:
		if _, err := publishFile(staged, published); err != nil {
			return nil, fmt.Errorf("publishing staged copy: %w", err)
		}
	default:
		_, err := db.Exec(`
			DELETE FROM archive_files WHERE path = ? AND state = 'pending'
		`, record.path)
		if err != nil {
			return nil, fmt.Errorf("discarding pending record: %w", err)
		}
		return nil, nil
	}
	if err := markFileReady(db, record.path, record.stagingPath); err != nil {
		return nil, err
	}
	if hasStaged {
		if err := os.Remove(staged); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("removing recovered staging file: %w", err), nil
		}
	}
	return nil, nil
}

func syncPublishedFile(path string) error {
	return errors.Join(syncPath(path), syncPath(filepath.Dir(path)))
}

// Verify path components before opening so links and special files are rejected.
func verifyPendingCopy(root, relative string, record pendingFile) (bool, error) {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(relative)), "/")
	path := root
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("checking %q: %w", path, err)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return false, fmt.Errorf("%q must be a directory", path)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return false, fmt.Errorf("%q must be a regular file", path)
		}
	}
	file, _, err := openRegularFile(path)
	if err != nil {
		return false, fmt.Errorf("opening %q: %w", path, err)
	}
	defer file.Close()
	checksum, size, err := copyAndHash(io.Discard, file)
	if err != nil {
		return false, fmt.Errorf("verifying %q: %w", path, err)
	}
	if checksum != record.checksum || size != record.size {
		return false, fmt.Errorf("size or SHA-256 mismatch for %q", path)
	}
	return true, nil
}
