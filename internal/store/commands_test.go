package store

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"miniredis/internal/resp"
)

func TestConditionalSetAndKeepTTL(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.NullBulk, "SET", "key", "a", "XX")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "a", "NX", "PX", "500")
	requireReply(t, s, resp.NullBulk, "SET", "key", "b", "NX")
	requireReply(t, s, resp.Bulk("a"), "GET", "key")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "b", "KEEPTTL", "XX")
	requireReply(t, s, resp.Integer(500), "PTTL", "key")
	for _, options := range [][]string{
		{"NX", "XX"}, {"KEEPTTL", "EX", "1"}, {"PX"}, {"PX", "0"}, {"EX", "1", "PX", "2"}, {"NX", "unsupported"},
	} {
		args := append([]string{"SET", "key", "bad"}, options...)
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
		requireReply(t, s, resp.Bulk("b"), "GET", "key")
		requireReply(t, s, resp.Integer(500), "PTTL", "key")
	}
	now = now.Add(500 * time.Millisecond)
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "new", "NX", "KEEPTTL")
	requireReply(t, s, resp.Integer(-1), "TTL", "key")
}
func TestMultiCommands(t *testing.T) {
	s := NewStore()
	requireReply(t, s, resp.Simple("OK"), "SET", "a", "old", "EX", "10")
	requireReply(t, s, resp.Simple("OK"), "MSET", "a", "one", "b", "two", "a", "last")
	requireReply(t, s, resp.Integer(-1), "TTL", "a")
	requireReply(t, s, "*4\r\n"+resp.Bulk("last")+resp.NullBulk+resp.Bulk("two")+resp.Bulk("last"), "MGET", "a", "missing", "b", "a")
	if got := s.Execute([]string{"MSET", "a", "bad", "b"}); !strings.HasPrefix(got, "-ERR") {
		t.Fatal(got)
	}
	requireReply(t, s, resp.Bulk("last"), "GET", "a")
	for _, args := range [][]string{{"MGET"}, {"MSET"}, {"SAVE", "extra"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatal(got)
		}
	}
}
func TestStrlenAppendAndPexpire(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, resp.Integer(0), "STRLEN", "key")
	requireReply(t, s, resp.Integer(3), "APPEND", "key", "abc")
	requireReply(t, s, resp.Integer(1), "PEXPIRE", "key", "1500")
	requireReply(t, s, resp.Integer(6), "APPEND", "key", "雪")
	requireReply(t, s, resp.Integer(6), "STRLEN", "key")
	requireReply(t, s, resp.Bulk("abc雪"), "GET", "key")
	requireReply(t, s, resp.Integer(1500), "PTTL", "key")
	requireReply(t, s, resp.Integer(0), "PEXPIRE", "missing", "10")
	now = now.Add(1500 * time.Millisecond)
	requireReply(t, s, resp.Integer(0), "STRLEN", "key")
	requireReply(t, s, resp.Integer(1), "APPEND", "key", "x")
	requireReply(t, s, resp.Integer(-1), "PTTL", "key")
	requireReply(t, s, resp.Integer(1), "PEXPIRE", "key", "0")
	requireReply(t, s, resp.Integer(-2), "PTTL", "key")
	requireReply(t, s, resp.Simple("OK"), "SET", "big", strings.Repeat("a", maxValueBytes))
	if got := s.Execute([]string{"APPEND", "big", "b"}); !strings.HasPrefix(got, "-ERR") {
		t.Fatal(got)
	}
	requireReply(t, s, resp.Integer(maxValueBytes), "STRLEN", "big")
	for _, args := range [][]string{{"STRLEN"}, {"APPEND", "key"}, {"PEXPIRE", "key"}, {"PEXPIRE", "key", "1.5"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
}
func TestOnlyOneNXWinner(t *testing.T) {
	s := NewStore()
	winners := make(chan string, 32)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			value := fmt.Sprint(i)
			if s.Execute([]string{"SET", "lock", value, "NX"}) == resp.Simple("OK") {
				winners <- value
			}
		}(i)
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatalf("got %d winners", len(winners))
	}
	requireReply(t, s, resp.Bulk(<-winners), "GET", "lock")
}
