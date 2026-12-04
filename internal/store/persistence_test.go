package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"miniredis/internal/resp"
)

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestSaveIfChangedSkipsUnchangedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "value", "EX", "10")
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	// Detect rewrites without deleting the snapshot or relying on sleeps.
	old := time.Unix(1, 0)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) {
		t.Fatal("unchanged data was written again")
	}
	requireReply(t, s, resp.Integer(6), "APPEND", "key", "!")
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	now = now.Add(10 * time.Second)
	if err := s.SaveIfChanged(); err != nil {
		t.Fatal(err)
	}
	if reloaded := openTestStore(t, path); len(reloaded.data) != 0 {
		t.Fatalf("expired key was kept: %v", reloaded.data)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("SAVE must always write: %v", err)
	}
}
func TestSnapshotRoundTripBinaryAndTTL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "snapshot.json")
	s := openTestStore(t, path)
	key, value := "\xff\x00key", "\xfe\r\n雪"
	requireReply(t, s, resp.Simple("OK"), "MSET", key, value, "", "")
	requireReply(t, s, resp.Simple("OK"), "SET", "session", "ok", "EX", "120")
	originalExpiry := s.data["session"].expires
	requireReply(t, s, resp.Simple("OK"), "SAVE")
	restored := openTestStore(t, path)
	requireReply(t, restored, resp.Bulk(value), "GET", key)
	requireReply(t, restored, resp.Bulk(""), "GET", "")
	if !restored.data["session"].expires.Equal(originalExpiry) {
		t.Fatal("expiration changed on restart")
	}
	// Simulate a key expiring while the server was stopped.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatal(err)
	}
	for i := range snap.Entries {
		if string(snap.Entries[i].Key) == "session" {
			snap.Entries[i].Expires = time.Now().Add(-time.Hour)
		}
	}
	data, err = json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	restored = openTestStore(t, path)
	requireReply(t, restored, resp.NullBulk, "GET", "session")
	requireReply(t, restored, resp.Integer(2), "DBSIZE")
}
func TestEmptySnapshotAndExpiredKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	now := time.Now()
	s.now = func() time.Time { return now }
	s.Execute([]string{"SET", "expired", "x", "PX", "1"})
	now = now.Add(time.Millisecond)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	restored := openTestStore(t, path)
	requireReply(t, restored, resp.Integer(0), "DBSIZE")
}
func TestInvalidSnapshotsRejectedWithoutModification(t *testing.T) {
	for _, data := range []string{
		"", "{", "null", "{}",
		`{"version":2,"entries":[]}`,
		`{"version":1,"entries":null}`,
		`{"version":1,"entries":[]} {}`,
		`{"version":1,"entries":[],"unknown":true}`,
		`{"version":1,"entries":[{"key":null,"value":""}]}`,
		`{"version":1,"entries":[{"key":"","value":""},{"key":"","value":""}]}`,
	} {
		path := filepath.Join(t.TempDir(), "snapshot.json")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Fatalf("accepted %q", data)
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != data {
			t.Fatal("invalid snapshot was modified")
		}
	}
}
func TestSaveFailureKeepsPreviousSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	s.Execute([]string{"SET", "x", "old"})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	previous, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Execute([]string{"SET", "x", "new"})
	// A regular file cannot be used as a snapshot directory.
	s.snapshotPath = filepath.Join(path, "snapshot.json")
	if err := s.Save(); err == nil {
		t.Fatal("expected save failure")
	}
	if reply := s.Execute([]string{"SAVE"}); !strings.HasPrefix(reply, "-ERR") {
		t.Fatal(reply)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(previous) {
		t.Fatal("previous snapshot changed")
	}
	requireReply(t, openTestStore(t, path), resp.Bulk("old"), "GET", "x")
	requireReply(t, s, resp.Bulk("new"), "GET", "x")
}
func TestConcurrentSavesAndAtomicMSET(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			value := strings.Repeat("x", n)
			for j := 0; j < 20; j++ {
				s.Execute([]string{"MSET", "a", value, "b", value})
				if err := s.Save(); err != nil {
					t.Error(err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	restored := openTestStore(t, path)
	if restored.data["a"].value != restored.data["b"].value {
		t.Fatal("partial MSET persisted")
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".miniredis-*.tmp"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary files retained: %v, %v", matches, err)
	}
}
func TestPersistenceDisabled(t *testing.T) {
	s := openTestStore(t, "")
	if err := s.Save(); err == nil {
		t.Fatal("SAVE must report disabled persistence")
	}
}

func TestSnapshotStableOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	keys := []string{"", "a", "b", "雪", "\xff"}
	for i := len(keys) - 1; i >= 0; i-- {
		requireReply(t, s, resp.Simple("OK"), "SET", keys[i], "value")
	}
	var previous string
	for attempt := 0; attempt < 5; attempt++ {
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var snap snapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			t.Fatal(err)
		}
		if len(snap.Entries) != len(keys) {
			t.Fatalf("got %d entries, want %d", len(snap.Entries), len(keys))
		}
		for i, entry := range snap.Entries {
			if string(entry.Key) != keys[i] {
				t.Fatalf("entry %d: got key %q, want %q", i, entry.Key, keys[i])
			}
		}
		if attempt > 0 && string(data) != previous {
			t.Fatal("unchanged store produced a different snapshot")
		}
		previous = string(data)
	}
}
