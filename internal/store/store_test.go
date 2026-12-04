package store

import (
	"strings"
	"sync"
	"testing"
	"time"

	"miniredis/internal/resp"
)

func requireReply(t *testing.T, s *Store, want string, args ...string) {
	t.Helper()
	if got := s.Execute(args); got != want {
		t.Fatalf("%q: got %q, want %q", args, got, want)
	}
}
func TestCommands(t *testing.T) {
	s := NewStore()
	requireReply(t, s, "+PONG\r\n", "ping")
	requireReply(t, s, resp.Bulk("hello\r\nworld\x00"), "ECHO", "hello\r\nworld\x00")
	requireReply(t, s, resp.NullBulk, "GET", "missing")
	requireReply(t, s, "+OK\r\n", "SET", "x", "41")
	requireReply(t, s, ":42\r\n", "INCR", "x")
	requireReply(t, s, ":41\r\n", "DECR", "x")
	requireReply(t, s, resp.Bulk("41"), "GET", "x")
	requireReply(t, s, ":2\r\n", "EXISTS", "x", "x", "missing")
	requireReply(t, s, ":1\r\n", "DEL", "x", "x")
	requireReply(t, s, ":0\r\n", "DBSIZE")
	requireReply(t, s, ":-1\r\n", "DECR", "new")
	for _, args := range [][]string{{"GET"}, {"SET", "x"}, {"NOPE\r\n+injected"}, {"SET", "x", "a", "NX", "XX"}, {"SET", "x", "a", "PX", "0"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR ") || strings.Count(got, "\r\n") != 1 {
			t.Fatalf("invalid error reply: %q", got)
		}
	}
}
func TestExpiration(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, "+OK\r\n", "SET", "x", "1", "PX", "1500")
	requireReply(t, s, ":1500\r\n", "PTTL", "x")
	requireReply(t, s, ":2\r\n", "TTL", "x")
	now = now.Add(time.Second)
	requireReply(t, s, ":2\r\n", "INCR", "x")
	requireReply(t, s, ":500\r\n", "PTTL", "x") // INCR preserves TTL
	now = now.Add(500 * time.Millisecond)
	requireReply(t, s, resp.NullBulk, "GET", "x") // exact expiration boundary
	requireReply(t, s, ":-2\r\n", "TTL", "x")
	requireReply(t, s, "+OK\r\n", "SET", "x", "a", "EX", "10")
	requireReply(t, s, ":1\r\n", "PERSIST", "x")
	requireReply(t, s, ":-1\r\n", "TTL", "x")
	requireReply(t, s, ":1\r\n", "EXPIRE", "x", "2")
	requireReply(t, s, "+OK\r\n", "SET", "x", "b")
	requireReply(t, s, ":-1\r\n", "TTL", "x") // SET removes TTL
	requireReply(t, s, ":1\r\n", "EXPIRE", "x", "0")
	requireReply(t, s, ":-2\r\n", "TTL", "x")
	requireReply(t, s, "+OK\r\n", "SET", "y", "1", "EX", "1")
	now = now.Add(time.Second)
	s.Sweep()
	if len(s.data) != 0 {
		t.Fatal("expired data retained")
	}
}
func TestOverflowAndInvalidIntegerDoNotMutate(t *testing.T) {
	for _, value := range []string{"9223372036854775807", "a", "01", "+1"} {
		s := NewStore()
		s.Execute([]string{"SET", "x", value})
		if got := s.Execute([]string{"INCR", "x"}); !strings.HasPrefix(got, "-ERR") {
			t.Fatal(got)
		}
		requireReply(t, s, resp.Bulk(value), "GET", "x")
	}
	s := NewStore()
	s.Execute([]string{"SET", "x", "-9223372036854775808"})
	if got := s.Execute([]string{"DECR", "x"}); !strings.HasPrefix(got, "-ERR") {
		t.Fatal(got)
	}
}
func TestAtomicIncrement(t *testing.T) {
	s := NewStore()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				s.Execute([]string{"INCR", "counter"})
			}
		}()
	}
	wg.Wait()
	requireReply(t, s, resp.Bulk("2000"), "GET", "counter")
}
