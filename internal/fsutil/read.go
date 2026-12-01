package fsutil

import (
	"os"
	"time"
)

// ReadFileWithRetry reads path, waiting out the same transient Windows locks
// that WriteFileAtomic retries on. A reader that opens a file while another
// writer's MoveFileEx is replacing it, or while an AV scanner or search indexer
// holds it, gets a sharing violation for a few milliseconds; without a retry that
// one collision fails the whole caller (a platform switch, for instance).
//
// Errors that are not transient locks, including os.ErrNotExist, return at once.
func ReadFileWithRetry(path string) ([]byte, error) {
	return readWithRetry(path, os.ReadFile)
}

// The read function is a parameter so tests can drive the loop with synthetic
// failures without OS-specific setup. Production callers pass os.ReadFile.
func readWithRetry(path string, read func(string) ([]byte, error)) ([]byte, error) {
	backoff := renameBackoffMin
	var (
		data []byte
		err  error
	)
	for attempt := 0; attempt < renameAttempts; attempt++ {
		if data, err = read(path); err == nil {
			return data, nil
		}
		if !isRetriableRenameErr(err) {
			return nil, err
		}
		if attempt == renameAttempts-1 {
			break
		}
		time.Sleep(backoff)
		if backoff < renameBackoffMax {
			backoff *= 2
		}
	}
	return nil, err
}
