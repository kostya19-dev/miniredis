package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConditionalSetAndKeepTTL(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, nullBulk, "SET", "key", "a", "XX")
	requireReply(t, s, simple("OK"), "SET", "key", "a", "NX", "PX", "500")
	requireReply(t, s, nullBulk, "SET", "key", "b", "NX")
	requireReply(t, s, bulk("a"), "GET", "key")
	requireReply(t, s, simple("OK"), "SET", "key", "b", "KEEPTTL", "XX")
	requireReply(t, s, integer(500), "PTTL", "key")
	for _, options := range [][]string{
		{"NX", "XX"}, {"KEEPTTL", "EX", "1"}, {"PX"}, {"PX", "0"}, {"EX", "1", "PX", "2"}, {"NX", "unsupported"},
	} {
		args := append([]string{"SET", "key", "bad"}, options...)
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
		requireReply(t, s, bulk("b"), "GET", "key")
		requireReply(t, s, integer(500), "PTTL", "key")
	}
	now = now.Add(500 * time.Millisecond)
	requireReply(t, s, simple("OK"), "SET", "key", "new", "NX", "KEEPTTL")
	requireReply(t, s, integer(-1), "TTL", "key")
}
func TestMultiCommands(t *testing.T) {
	s := NewStore()
	requireReply(t, s, simple("OK"), "SET", "a", "old", "EX", "10")
	requireReply(t, s, simple("OK"), "MSET", "a", "one", "b", "two", "a", "last")
	requireReply(t, s, integer(-1), "TTL", "a")
	requireReply(t, s, "*4\r\n"+bulk("last")+nullBulk+bulk("two")+bulk("last"), "MGET", "a", "missing", "b", "a")
	if got := s.Execute([]string{"MSET", "a", "bad", "b"}); !strings.HasPrefix(got, "-ERR") {
		t.Fatal(got)
	}
	requireReply(t, s, bulk("last"), "GET", "a")
	for _, args := range [][]string{{"MGET"}, {"MSET"}, {"SAVE", "extra"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatal(got)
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
			if s.Execute([]string{"SET", "lock", value, "NX"}) == simple("OK") {
				winners <- value
			}
		}(i)
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatalf("got %d winners", len(winners))
	}
	requireReply(t, s, bulk(<-winners), "GET", "lock")
}
