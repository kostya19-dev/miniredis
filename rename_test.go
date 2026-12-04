package main

import (
	"testing"
	"time"
)

func TestRename(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, failure("no such key"), "RENAME", "missing", "other")
	requireReply(t, s, failure("no such key"), "RENAMENX", "missing", "other")
	requireReply(t, s, simple("OK"), "SET", "old", "value", "EX", "30")
	requireReply(t, s, simple("OK"), "RENAME", "old", "new")
	requireReply(t, s, integer(0), "EXISTS", "old")
	requireReply(t, s, bulk("value"), "GET", "new")
	requireReply(t, s, integer(30), "TTL", "new")
	requireReply(t, s, simple("OK"), "RENAME", "new", "new")
	requireReply(t, s, bulk("value"), "GET", "new")
	requireReply(t, s, simple("OK"), "SET", "taken", "other")
	requireReply(t, s, integer(0), "RENAMENX", "new", "taken")
	requireReply(t, s, integer(0), "RENAMENX", "new", "new")
	requireReply(t, s, simple("OK"), "RENAME", "new", "taken")
	requireReply(t, s, bulk("value"), "GET", "taken")
	requireReply(t, s, integer(1), "RENAMENX", "taken", "free")
	requireReply(t, s, "*2\r\n"+nullBulk+bulk("value"), "MGET", "taken", "free")
	requireReply(t, s, failure("wrong number of arguments for 'rename' command"), "RENAME", "free")
}
