//go:build windows

package fsutil

import (
	"errors"
	"os"
	"testing"
)

func TestReadWithRetry_RetriesSharingViolation(t *testing.T) {
	attempts := 0
	data, err := readWithRetry("settings.json", func(string) ([]byte, error) {
		attempts++
		if attempts < 3 {
			return nil, &os.PathError{Op: "open", Path: "settings.json", Err: errnoSharingViolation}
		}
		return []byte("{}"), nil
	})
	if err != nil {
		t.Fatalf("expected nil after retries, got %v", err)
	}
	if string(data) != "{}" {
		t.Fatalf("data = %q, want {}", data)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
}

func TestReadWithRetry_GivesUpAfterBoundedAttempts(t *testing.T) {
	attempts := 0
	stuck := &os.PathError{Op: "open", Path: "settings.json", Err: errnoSharingViolation}
	_, err := readWithRetry("settings.json", func(string) ([]byte, error) {
		attempts++
		return nil, stuck
	})
	if !errors.Is(err, errnoSharingViolation) {
		t.Fatalf("expected the last error to propagate, got %v", err)
	}
	if attempts != renameAttempts {
		t.Fatalf("expected %d attempts, got %d", renameAttempts, attempts)
	}
}
