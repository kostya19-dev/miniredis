package main

import (
	"strings"
	"testing"
	"time"
)

func TestSetexAndSetnx(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, simple("OK"), "SETEX", "session", "10", "token")
	requireReply(t, s, integer(10), "TTL", "session")
	requireReply(t, s, simple("OK"), "PSETEX", "session", "1500", "next")
	requireReply(t, s, integer(1500), "PTTL", "session")
	requireReply(t, s, bulk("next"), "GET", "session")
	for _, args := range [][]string{
		{"SETEX", "session", "0", "x"}, {"SETEX", "session", "-1", "x"}, {"PSETEX", "session", "soon", "x"}, {"SETEX", "session", "10"},
	} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
	requireReply(t, s, bulk("next"), "GET", "session")
	requireReply(t, s, integer(0), "SETNX", "session", "other")
	requireReply(t, s, integer(1), "SETNX", "lock", "owner")
	requireReply(t, s, integer(-1), "TTL", "lock")
	now = now.Add(2 * time.Second)
	requireReply(t, s, integer(1), "SETNX", "session", "fresh")
	requireReply(t, s, bulk("fresh"), "GET", "session")
}

func TestMsetnx(t *testing.T) {
	s := NewStore()
	requireReply(t, s, integer(1), "MSETNX", "a", "1", "b", "2")
	requireReply(t, s, integer(0), "MSETNX", "c", "3", "a", "changed")
	requireReply(t, s, "*3\r\n"+bulk("1")+bulk("2")+nullBulk, "MGET", "a", "b", "c")
	requireReply(t, s, integer(1), "MSETNX", "c", "3", "d", "4", "c", "last")
	requireReply(t, s, bulk("last"), "GET", "c")
	for _, args := range [][]string{{"MSETNX"}, {"MSETNX", "e"}, {"MSETNX", "e", "5", "f"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
	requireReply(t, s, integer(0), "EXISTS", "e")
}
