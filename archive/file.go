package archive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// openRegularFile returns an open regular file and its initial metadata.
// The caller owns the returned file. Failures leave no file open.
func openRegularFile(path string) (*os.File, os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil { return nil, nil, err }
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, nil, fmt.Errorf("%q must be a regular file", path)
	}
	return file, info, nil
}

func rejectArchiveSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("archive path %q must not be a symlink", path)
	}
	return nil
}

const fileChangedMessage = "%q changed while reading"

// checkUnchanged compares the current size and modification time with an earlier stat.
// It detects common changes, but does not provide a filesystem snapshot.
func checkUnchanged(file *os.File, before os.FileInfo) error {
	after, err := file.Stat()
	if err != nil {
		return fmt.Errorf("checking whether %q changed: %w", file.Name(), err)
	}
	if before.Size() != after.Size() ||
		!before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf(fileChangedMessage, file.Name())
	}
	return nil
}

// copyAndHash rewinds a regular source, copies it, and returns its SHA256 and size.
// Use io.Discard as destination to hash without storing a copy.
// The caller owns both resources and handles destination syncing and closing.
func copyAndHash(
	destination io.Writer,
	source *os.File,
) (checksum string, size int64, err error) {
	before, err := source.Stat()
	if err != nil { return "", 0, err }
	if _, err := source.Seek(0, io.SeekStart); err != nil { return "", 0, err }
	hasher := sha256.New()
	size, err = io.Copy(io.MultiWriter(destination, hasher), source)
	if err != nil {
		return "", size, fmt.Errorf("copying and hashing %q: %w", source.Name(), err)
	}
	if err := checkUnchanged(source, before); err != nil { return "", size, err }
	if size != before.Size() {
		return "", size, fmt.Errorf(fileChangedMessage, source.Name())
	}
	return hex.EncodeToString(hasher.Sum(nil)), size, nil
}

// verifyFileContent reads a regular file back and checks its SHA-256 and size.
func verifyFileContent(path, expectedChecksum string, expectedSize int64) error {
	file, _, err := openRegularFile(path)
	if err != nil {
		return fmt.Errorf("opening %q: %w", path, err)
	}
	defer file.Close()

	checksum, size, err := copyAndHash(io.Discard, file)
	if err != nil {
		return fmt.Errorf("verifying %q: %w", path, err)
	}
	if checksum != expectedChecksum || size != expectedSize {
		return fmt.Errorf("size or SHA-256 mismatch for %q", path)
	}
	return nil
}

// equalFiles rewinds and compares two open regular files without closing them.
// Both files are checked for size and modification-time changes during comparison.
func equalFiles(first, second *os.File) (bool, error) {
	firstBefore, err := first.Stat()
	if err != nil { return false, err }
	secondBefore, err := second.Stat()
	if err != nil { return false, err }
	for _, file := range []*os.File{first, second} {
		if _, err := file.Seek(0, io.SeekStart); err != nil { return false, err }
	}

	var firstBuffer, secondBuffer [64 * 1024]byte
	equal := true
	for {
		firstCount, firstErr := io.ReadFull(first, firstBuffer[:])
		if firstErr != nil && firstErr != io.EOF && firstErr != io.ErrUnexpectedEOF {
			return false, fmt.Errorf("reading %q: %w", first.Name(), firstErr)
		}
		secondCount, secondErr := io.ReadFull(second, secondBuffer[:])
		if secondErr != nil && secondErr != io.EOF && secondErr != io.ErrUnexpectedEOF {
			return false, fmt.Errorf("reading %q: %w", second.Name(), secondErr)
		}
		if !bytes.Equal(firstBuffer[:firstCount], secondBuffer[:secondCount]) {
			equal = false
			break
		}
		// EOF and ErrUnexpectedEOF both mark the final chunk.
		if firstErr != nil || secondErr != nil {
			break
		}
	}
	if err := checkUnchanged(first, firstBefore); err != nil { return false, err }
	if err := checkUnchanged(second, secondBefore); err != nil { return false, err }
	return equal, nil
}
