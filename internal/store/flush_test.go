package store

import (
	"path/filepath"
	"testing"

	"miniredis/internal/resp"
)

func TestFlush(t *testing.T) {
	s := NewStore()
	requireReply(t, s, resp.Simple("OK"), "MSET", "a", "1", "b", "2")
	requireReply(t, s, resp.Simple("OK"), "FLUSHDB")
	requireReply(t, s, resp.Integer(0), "DBSIZE")
	requireReply(t, s, resp.Simple("OK"), "SET", "a", "1", "EX", "10")
	requireReply(t, s, resp.Simple("OK"), "FLUSHALL", "async")
	requireReply(t, s, resp.Integer(-2), "TTL", "a")
	requireReply(t, s, resp.Simple("OK"), "FLUSHDB", "SYNC")
	requireReply(t, s, resp.Error("syntax error"), "FLUSHDB", "LATER")
	requireReply(t, s, resp.Error("syntax error"), "FLUSHALL", "SYNC", "ASYNC")
}

func TestFlushIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	requireReply(t, s, resp.Simple("OK"), "SET", "a", "1")
	requireReply(t, s, resp.Simple("OK"), "SAVE")
	requireReply(t, s, resp.Simple("OK"), "FLUSHALL")
	requireReply(t, s, resp.Simple("OK"), "SAVE")
	requireReply(t, openTestStore(t, path), resp.Integer(0), "DBSIZE")
}
