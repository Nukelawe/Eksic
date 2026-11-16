package archive

import (
	"crypto/sha256"
	"encoding/hex"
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

// Ingest coordinates file storage. Catalogue persistence will be added here.
func Ingest(source, archivePath, metadata string, symlink bool) (string, error) {
	_, err := storeFile(source, archivePath)
	return "", err
}

// IngestedFile describes an archived file. Metadata is returned, not persisted.
type IngestedFile struct {
	Filename     string    `json:"filename"`
	ArchivedPath string    `json:"archived_path"`
	FilingTime   time.Time `json:"filing_time"`
	MIMEType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	SHA256       string    `json:"sha256"`
}

// Check that the archive path is valid and the directory exists.
// On success, return the absolute path of the archive
func archiveDirectory(archivePath string) (string, error) {
	if archivePath == "" {
		return "", errors.New("archive path is required")
	}
	path, err := filepath.Abs(archivePath)
	if err != nil {
		return "", err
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

// storeFile copies a regular file to archive/YYYY/MM/DD/<sha256>, using UTC ingestion
// time. Same-day duplicates share storage; copies across dates remain separate.
// The archive path is required and must already exist.
// Only dated subdirectories are created. The source is never modified.
func storeFile(source, archivePath string) (IngestedFile, error) {
	var result IngestedFile
	archivePath, err := archiveDirectory(archivePath)
	if err != nil {
		return result, err
	}

	source_path, err := filepath.Abs(source)
	if err != nil {
		return result, err
	}
	source_file, err := os.Open(source_path)
	if err != nil {
		return result, err
	}
	defer source_file.Close()
	before, err := source_file.Stat()
	if err != nil {
		return result, err
	}
	if !before.Mode().IsRegular() {
		return result, errors.New("source must be a regular file")
	}

	// create timestamp based directories
	timestamp := time.Now().UTC()
	dest_dir := archivePath
	for _, part := range strings.Split(timestamp.Format("2006/01/02"), "/") {
		dest_dir = filepath.Join(dest_dir, part)
		if err := os.Mkdir(dest_dir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return result, err
		}
	}

	// create a temp file in the destination directory
	temp_file, err := os.CreateTemp(dest_dir, ".filing-*")
	if err != nil {
		return result, err
	}
	defer os.Remove(temp_file.Name())
	defer temp_file.Close()

	// copy the source file into a temp file and hashing function
	hash := sha256.New()
	copy_size, err := io.Copy(io.MultiWriter(temp_file, hash), source_file)
	if err != nil {
		return result, err
	}

	after, err := source_file.Stat()
	if err != nil {
		return result, err
	}

	if before.Size() != after.Size() ||
		!before.ModTime().Equal(after.ModTime()) ||
		copy_size != before.Size() {
		return result, errors.New("source changed during filing; retry the import")
	}

	// flush to disk and close the file
	if err := temp_file.Sync(); err != nil {
		return result, err
	}
	if err := temp_file.Close(); err != nil {
		return result, err
	}

	mimeType, err := detectMIME(temp_file.Name())
	if err != nil {
		return result, err // type check failed
	}
	checksum := hex.EncodeToString(hash.Sum(nil))
	dest := filepath.Join(dest_dir, checksum)

	// Publish atomically without replacing existing content.
	if err := os.Link(temp_file.Name(), dest); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return result, err
		}
		// destination already exists

		existing, err := os.Open(dest)
		if err != nil {
			return result, err
		}
		existingHash := sha256.New()
		_, copyErr := io.Copy(existingHash, existing)
		closeErr := existing.Close()
		if copyErr != nil {
			return result, copyErr
		}
		if closeErr != nil {
			return result, closeErr
		}
		if hex.EncodeToString(existingHash.Sum(nil)) != checksum {
			return result, fmt.Errorf("archive content mismatch: %s", dest)
		}
		// existing file is identical to source -> no action needed
	}
	return IngestedFile{
		filepath.Base(source),
		dest,
		timestamp,
		mimeType,
		copy_size,
		checksum,
	}, nil
}

func detectMIME(path string) (string, error) {
	if command, err := exec.LookPath("file"); err == nil {
		output, err := exec.Command(command, "--brief", "--mime-type", "--", path).Output()
		if err != nil {
			return "", err
		}
		if value := strings.TrimSpace(string(output)); value != "" {
			return value, nil
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buffer := make([]byte, 512)
	n, err := f.Read(buffer)
	if err != nil && err != io.EOF {
		return "", err
	}
	value, _, err := mime.ParseMediaType(http.DetectContentType(buffer[:n]))
	return value, err
}
