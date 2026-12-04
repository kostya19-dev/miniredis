package main

import (
	"path/filepath"
	"testing"
)

func TestFlush(t *testing.T) {
	s := NewStore()
	requireReply(t, s, simple("OK"), "MSET", "a", "1", "b", "2")
	requireReply(t, s, simple("OK"), "FLUSHDB")
	requireReply(t, s, integer(0), "DBSIZE")
	requireReply(t, s, simple("OK"), "SET", "a", "1", "EX", "10")
	requireReply(t, s, simple("OK"), "FLUSHALL", "async")
	requireReply(t, s, integer(-2), "TTL", "a")
	requireReply(t, s, simple("OK"), "FLUSHDB", "SYNC")
	requireReply(t, s, failure("syntax error"), "FLUSHDB", "LATER")
	requireReply(t, s, failure("syntax error"), "FLUSHALL", "SYNC", "ASYNC")
}

func TestFlushIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	requireReply(t, s, simple("OK"), "SET", "a", "1")
	requireReply(t, s, simple("OK"), "SAVE")
	requireReply(t, s, simple("OK"), "FLUSHALL")
	requireReply(t, s, simple("OK"), "SAVE")
	requireReply(t, openTestStore(t, path), integer(0), "DBSIZE")
}
