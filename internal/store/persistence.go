package store

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

const maxSnapshotBytes = 256 << 20

type snapshotEntry struct {
	Key     []byte    `json:"key"`
	Value   []byte    `json:"value"`
	Expires time.Time `json:"expires"`
}
type snapshot struct {
	Version int             `json:"version"`
	Entries []snapshotEntry `json:"entries"`
}

// OpenStore is called before accepting clients. Invalid files are never replaced.
func OpenStore(path string) (*Store, error) {
	s := NewStore()
	s.snapshotPath = path
	if path == "" {
		return s, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > maxSnapshotBytes {
		return nil, errors.New("snapshot exceeds 256 MiB")
	}
	decoder := json.NewDecoder(io.LimitReader(f, maxSnapshotBytes+1))
	decoder.DisallowUnknownFields()
	var snap snapshot
	if err := decoder.Decode(&snap); err != nil {
		return nil, fmt.Errorf("invalid snapshot: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("trailing snapshot data")
	}
	if snap.Version != 1 || snap.Entries == nil {
		return nil, errors.New("unsupported or incomplete snapshot")
	}
	seen := make(map[string]bool, len(snap.Entries))
	now := s.now()
	for _, e := range snap.Entries {
		if e.Key == nil || e.Value == nil {
			return nil, errors.New("missing key or value")
		}
		key := string(e.Key)
		if seen[key] {
			return nil, errors.New("duplicate snapshot key")
		}
		seen[key] = true
		if !e.Expires.IsZero() && !now.Before(e.Expires) {
			continue
		}
		s.data[key] = entry{value: string(e.Value), expires: e.Expires}
	}
	return s, nil
}

// Save serializes with mutations and other saves. Snapshotting pauses commands.
// Write -> fsync -> close -> rename -> directory fsync; failures before rename
// leave the previous snapshot intact. []byte keeps arbitrary binary keys intact.
func (s *Store) Save() error {
	return s.save(true)
}

func (s *Store) SaveIfChanged() error {
	return s.save(false)
}

func (s *Store) save(force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshotPath == "" {
		return errors.New("persistence is disabled")
	}
	s.prune(s.now())
	snap := snapshot{Version: 1, Entries: make([]snapshotEntry, 0, len(s.data))}
	keys := make([]string, 0, len(s.data))
	for key := range s.data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		e := s.data[key]
		snap.Entries = append(snap.Entries, snapshotEntry{[]byte(key), []byte(e.value), e.expires})
	}
	encoded, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if len(encoded) > maxSnapshotBytes {
		return errors.New("snapshot exceeds 256 MiB")
	}
	digest := sha256.Sum256(encoded)
	if !force && s.saved && digest == s.savedDigest {
		// Unchanged memory is only safe to skip while its snapshot still exists.
		info, err := os.Stat(s.snapshotPath)
		if err == nil {
			if !info.Mode().IsRegular() {
				return errors.New("snapshot path is not a regular file")
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	dir := filepath.Dir(s.snapshotPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".miniredis-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := f.Write(encoded); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), s.snapshotPath); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	s.saved, s.savedDigest = true, digest
	return nil
}

func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
