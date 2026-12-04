package store

import (
	"os"
	"path/filepath"
	"testing"

	"miniredis/internal/resp"
)

func TestAutosaveRestoresMissingSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	requireReply(t, s, resp.Simple("OK"), "SET", "session", "hello\x00world", "EX", "600")
	deadline := s.data["session"].expires
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	restored := openTestStore(t, path)
	requireReply(t, restored, resp.Bulk("hello\x00world"), "GET", "session")
	if !restored.data["session"].expires.Equal(deadline) {
		t.Fatal("restoring a missing snapshot changed the expiration")
	}
}

func TestAutosaveReportsInvalidDestinationAndRetries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "value")
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveIfChanged(); err == nil {
		t.Fatal("reported a successful autosave with a directory at the snapshot path")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	requireReply(t, openTestStore(t, path), resp.Bulk("value"), "GET", "key")
}
