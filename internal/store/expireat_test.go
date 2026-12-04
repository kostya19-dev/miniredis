package store

import (
	"strings"
	"testing"
	"time"

	"miniredis/internal/resp"
)

func TestExpireAt(t *testing.T) {
	s := NewStore()
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Integer(0), "EXPIREAT", "missing", "2000")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "value")
	requireReply(t, s, resp.Integer(1), "EXPIREAT", "key", "1060")
	requireReply(t, s, resp.Integer(60), "TTL", "key")
	requireReply(t, s, resp.Integer(1), "PEXPIREAT", "key", "1000250")
	requireReply(t, s, resp.Integer(250), "PTTL", "key")
	requireReply(t, s, resp.Integer(1), "EXPIREAT", "key", "1000")
	requireReply(t, s, resp.Integer(0), "EXISTS", "key")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "value")
	requireReply(t, s, resp.Integer(1), "EXPIREAT", "key", "-9223372036854775808")
	requireReply(t, s, resp.Integer(0), "EXISTS", "key")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "value")
	for _, args := range [][]string{
		{"EXPIREAT", "key", "253402300800"}, {"PEXPIREAT", "key", "253402300800000"}, {"EXPIREAT", "key", "soon"}, {"EXPIREAT", "key"},
	} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
	requireReply(t, s, resp.Integer(-1), "TTL", "key")
}

func TestExpireTime(t *testing.T) {
	s := NewStore()
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Integer(-2), "EXPIRETIME", "missing")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "value")
	requireReply(t, s, resp.Integer(-1), "PEXPIRETIME", "key")
	requireReply(t, s, resp.Integer(1), "PEXPIRE", "key", "1500")
	requireReply(t, s, resp.Integer(1001), "EXPIRETIME", "key")
	requireReply(t, s, resp.Integer(1001500), "PEXPIRETIME", "key")
	now = now.Add(2 * time.Second)
	requireReply(t, s, resp.Integer(-2), "EXPIRETIME", "key")
	if got := s.Execute([]string{"EXPIRETIME"}); !strings.HasPrefix(got, "-ERR") {
		t.Fatal(got)
	}
}
