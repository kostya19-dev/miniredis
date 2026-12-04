package store

import (
	"strings"
	"testing"
	"time"

	"miniredis/internal/resp"
)

func TestSetexAndSetnx(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Simple("OK"), "SETEX", "session", "10", "token")
	requireReply(t, s, resp.Integer(10), "TTL", "session")
	requireReply(t, s, resp.Simple("OK"), "PSETEX", "session", "1500", "next")
	requireReply(t, s, resp.Integer(1500), "PTTL", "session")
	requireReply(t, s, resp.Bulk("next"), "GET", "session")
	for _, args := range [][]string{
		{"SETEX", "session", "0", "x"}, {"SETEX", "session", "-1", "x"}, {"PSETEX", "session", "soon", "x"}, {"SETEX", "session", "10"},
	} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
	requireReply(t, s, resp.Bulk("next"), "GET", "session")
	requireReply(t, s, resp.Integer(0), "SETNX", "session", "other")
	requireReply(t, s, resp.Integer(1), "SETNX", "lock", "owner")
	requireReply(t, s, resp.Integer(-1), "TTL", "lock")
	now = now.Add(2 * time.Second)
	requireReply(t, s, resp.Integer(1), "SETNX", "session", "fresh")
	requireReply(t, s, resp.Bulk("fresh"), "GET", "session")
}

func TestMsetnx(t *testing.T) {
	s := NewStore()
	requireReply(t, s, resp.Integer(1), "MSETNX", "a", "1", "b", "2")
	requireReply(t, s, resp.Integer(0), "MSETNX", "c", "3", "a", "changed")
	requireReply(t, s, "*3\r\n"+resp.Bulk("1")+resp.Bulk("2")+resp.NullBulk, "MGET", "a", "b", "c")
	requireReply(t, s, resp.Integer(1), "MSETNX", "c", "3", "d", "4", "c", "last")
	requireReply(t, s, resp.Bulk("last"), "GET", "c")
	for _, args := range [][]string{{"MSETNX"}, {"MSETNX", "e"}, {"MSETNX", "e", "5", "f"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
	requireReply(t, s, resp.Integer(0), "EXISTS", "e")
}
