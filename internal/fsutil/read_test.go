package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReadWithRetry_MissingFileFailsImmediately(t *testing.T) {
	attempts := 0
	_, err := readWithRetry("missing.json", func(p string) ([]byte, error) {
		attempts++
		return os.ReadFile(filepath.Join(t.TempDir(), p))
	})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected ErrNotExist, got %v", err)
	}
	if attempts != 1 {
		t.Fatalf("expected 1 attempt, got %d", attempts)
	}
}

func TestReadFileWithRetry_ReadsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"a":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := ReadFileWithRetry(path)
	if err != nil || string(data) != `{"a":1}` {
		t.Fatalf("ReadFileWithRetry = %q, %v", data, err)
	}
}
