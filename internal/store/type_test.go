package store

import (
	"testing"
	"time"

	"miniredis/internal/resp"
)

func TestTypeAndUnlink(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Simple("none"), "TYPE", "missing")
	requireReply(t, s, resp.Simple("OK"), "MSET", "a", "1", "b", "2")
	requireReply(t, s, resp.Simple("OK"), "SET", "c", "3", "PX", "10")
	requireReply(t, s, resp.Simple("string"), "TYPE", "a")
	requireReply(t, s, resp.Simple("string"), "TYPE", "c")
	now = now.Add(time.Second)
	requireReply(t, s, resp.Simple("none"), "TYPE", "c")
	requireReply(t, s, resp.Integer(2), "UNLINK", "a", "b", "c", "a")
	requireReply(t, s, resp.Integer(0), "DBSIZE")
	requireReply(t, s, resp.Error("wrong number of arguments for 'unlink' command"), "UNLINK")
	requireReply(t, s, resp.Error("wrong number of arguments for 'type' command"), "TYPE")
}
