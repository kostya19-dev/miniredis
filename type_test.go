package main

import (
	"testing"
	"time"
)

func TestTypeAndUnlink(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, simple("none"), "TYPE", "missing")
	requireReply(t, s, simple("OK"), "MSET", "a", "1", "b", "2")
	requireReply(t, s, simple("OK"), "SET", "c", "3", "PX", "10")
	requireReply(t, s, simple("string"), "TYPE", "a")
	requireReply(t, s, simple("string"), "TYPE", "c")
	now = now.Add(time.Second)
	requireReply(t, s, simple("none"), "TYPE", "c")
	requireReply(t, s, integer(2), "UNLINK", "a", "b", "c", "a")
	requireReply(t, s, integer(0), "DBSIZE")
	requireReply(t, s, failure("wrong number of arguments for 'unlink' command"), "UNLINK")
	requireReply(t, s, failure("wrong number of arguments for 'type' command"), "TYPE")
}
