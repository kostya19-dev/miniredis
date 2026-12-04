package store

import (
	"testing"
	"time"

	"miniredis/internal/resp"
)

func TestRename(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Error("no such key"), "RENAME", "missing", "other")
	requireReply(t, s, resp.Error("no such key"), "RENAMENX", "missing", "other")
	requireReply(t, s, resp.Simple("OK"), "SET", "old", "value", "EX", "30")
	requireReply(t, s, resp.Simple("OK"), "RENAME", "old", "new")
	requireReply(t, s, resp.Integer(0), "EXISTS", "old")
	requireReply(t, s, resp.Bulk("value"), "GET", "new")
	requireReply(t, s, resp.Integer(30), "TTL", "new")
	requireReply(t, s, resp.Simple("OK"), "RENAME", "new", "new")
	requireReply(t, s, resp.Bulk("value"), "GET", "new")
	requireReply(t, s, resp.Simple("OK"), "SET", "taken", "other")
	requireReply(t, s, resp.Integer(0), "RENAMENX", "new", "taken")
	requireReply(t, s, resp.Integer(0), "RENAMENX", "new", "new")
	requireReply(t, s, resp.Simple("OK"), "RENAME", "new", "taken")
	requireReply(t, s, resp.Bulk("value"), "GET", "taken")
	requireReply(t, s, resp.Integer(1), "RENAMENX", "taken", "free")
	requireReply(t, s, "*2\r\n"+resp.NullBulk+resp.Bulk("value"), "MGET", "taken", "free")
	requireReply(t, s, resp.Error("wrong number of arguments for 'rename' command"), "RENAME", "free")
}
