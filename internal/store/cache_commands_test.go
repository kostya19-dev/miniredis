package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"miniredis/internal/resp"
)

func TestGetDelOnlyOneConsumer(t *testing.T) {
	s := NewStore()
	value := "\xff\x00\r\n雪"
	requireReply(t, s, resp.Simple("OK"), "SET", "token", value, "EX", "60")
	replies := make(chan string, 32)
	var wg sync.WaitGroup
	for i := 0; i < cap(replies); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies <- s.Execute([]string{"GETDEL", "token"})
		}()
	}
	wg.Wait()
	close(replies)
	winners := 0
	for reply := range replies {
		if reply == resp.Bulk(value) {
			winners++
		} else if reply != resp.NullBulk {
			t.Fatalf("unexpected reply: %q", reply)
		}
	}
	if winners != 1 {
		t.Fatalf("token consumed %d times", winners)
	}
	requireReply(t, s, resp.Integer(-2), "PTTL", "token")
	requireReply(t, s, resp.Simple("OK"), "SET", "", "")
	requireReply(t, s, resp.Bulk(""), "getdel", "")
	requireReply(t, s, resp.NullBulk, "GETDEL", "")
}

func TestGetExExpirationModes(t *testing.T) {
	cases := []struct {
		name    string
		options []string
		ttl     int64
	}{
		{"keep", nil, 5000},
		{"seconds", []string{"EX", "2"}, 2000},
		{"milliseconds", []string{"px", "1500"}, 1500},
		{"timestamp", []string{"EXAT", "102"}, 2000},
		{"timestamp_ms", []string{"PXAT", "101500"}, 1500},
		{"persist", []string{"persist"}, -1},
		{"past", []string{"EXAT", "99"}, -2},
		{"exact_boundary", []string{"PXAT", "100000"}, -2},
		{"distant_future", []string{"PXAT", "253402300799999"}, 253402300699999},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStore()
			now := time.Unix(100, 0)
			s.now = func() time.Time { return now }
			value := "a\x00\r\n雪"
			requireReply(t, s, resp.Simple("OK"), "SET", "session", value, "EX", "5")
			args := append([]string{"GETEX", "session"}, tc.options...)
			requireReply(t, s, resp.Bulk(value), args...)
			requireReply(t, s, resp.Integer(tc.ttl), "PTTL", "session")
			if tc.ttl > 0 && tc.ttl < 10000 {
				now = now.Add(time.Duration(tc.ttl) * time.Millisecond)
				requireReply(t, s, resp.NullBulk, "GETEX", "session", "EX", "60")
				requireReply(t, s, resp.Integer(-2), "PTTL", "session")
			}
		})
	}
}

func TestGetExInvalidOptionsLeaveValueAndTTL(t *testing.T) {
	for _, options := range [][]string{
		{"EX"}, {"EX", "0"}, {"PX", "-1"}, {"EX", "01"}, {"EX", "+1"},
		{"EX", "9223372036854775807"}, {"PX", "9223372036854775807"},
		{"EXAT", "0"}, {"PXAT", "-1"}, {"EXAT", "253402300800"},
		{"PXAT", "253402300800000"}, {"PXAT", "bad"},
		{"EX", "1", "PX", "2"}, {"PERSIST", "EX", "1"},
		{"PERSIST", "PERSIST"}, {"EX", "1", "EX", "2"}, {"NX"},
	} {
		t.Run(strings.Join(options, "_"), func(t *testing.T) {
			s := NewStore()
			s.now = func() time.Time { return time.Unix(100, 0) }
			requireReply(t, s, resp.Simple("OK"), "SET", "session", "original", "EX", "5")
			for _, key := range []string{"session", "missing"} {
				reply := s.Execute(append([]string{"GETEX", key}, options...))
				if !strings.HasPrefix(reply, "-ERR ") {
					t.Fatalf("accepted invalid request for %s: %q", key, reply)
				}
			}
			requireReply(t, s, resp.Bulk("original"), "GET", "session")
			requireReply(t, s, resp.Integer(5000), "PTTL", "session")
			requireReply(t, s, resp.Integer(1), "DBSIZE")
		})
	}
}

func TestMissingAndExpiredReadModifyKeys(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	for _, command := range [][]string{
		{"GETDEL", "missing"}, {"GETEX", "missing"},
		{"GETEX", "missing", "EX", "2"}, {"GETEX", "missing", "PERSIST"},
	} {
		requireReply(t, s, resp.NullBulk, command...)
		requireReply(t, s, resp.Integer(0), "DBSIZE")
	}
	requireReply(t, s, resp.Simple("OK"), "SET", "expired", "not an integer", "PX", "1")
	now = now.Add(time.Millisecond)
	requireReply(t, s, resp.NullBulk, "GETDEL", "expired")
	requireReply(t, s, resp.Integer(3), "INCRBY", "expired", "3")
	requireReply(t, s, resp.Integer(-1), "PTTL", "expired")
}

func TestCounterDeltasAndBoundaries(t *testing.T) {
	cases := []struct{ value, command, delta, result string }{
		{"41", "INCRBY", "5", "46"}, {"41", "DECRBY", "5", "36"},
		{"41", "incrby", "-5", "36"}, {"41", "decrby", "-5", "46"},
		{"41", "INCRBY", "0", "41"},
		{"0", "INCRBY", "-9223372036854775808", "-9223372036854775808"},
		{"0", "INCRBY", "9223372036854775807", "9223372036854775807"},
		{"-1", "DECRBY", "9223372036854775807", "-9223372036854775808"},
		{"-9223372036854775808", "INCRBY", "9223372036854775807", "-1"},
		{"9223372036854775807", "INCRBY", "-9223372036854775808", "-1"},
		{"9223372036854775807", "DECRBY", "-1", ""},
		{"-9223372036854775808", "INCRBY", "-1", ""},
		{"1", "INCRBY", "9223372036854775807", ""},
		{"-1", "INCRBY", "-9223372036854775808", ""},
		{"-1", "DECRBY", "-9223372036854775808", ""},
		{"word", "INCRBY", "1", ""}, {"01", "DECRBY", "1", ""},
		{"41", "INCRBY", "01", ""}, {"41", "INCRBY", "+1", ""},
		{"41", "DECRBY", "9223372036854775808", ""},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			s := NewStore()
			s.now = func() time.Time { return time.Unix(100, 0) }
			requireReply(t, s, resp.Simple("OK"), "SET", "counter", tc.value, "EX", "5")
			reply := s.Execute([]string{tc.command, "counter", tc.delta})
			value := tc.result
			if value == "" {
				value = tc.value
				if !strings.HasPrefix(reply, "-ERR ") {
					t.Fatalf("expected error: %q", reply)
				}
			} else if reply != ":"+value+"\r\n" {
				t.Fatalf("got %q, expected integer %s", reply, value)
			}
			requireReply(t, s, resp.Bulk(value), "GET", "counter")
			requireReply(t, s, resp.Integer(5000), "PTTL", "counter")
		})
	}
	s := NewStore()
	requireReply(t, s, resp.Integer(-10), "DECRBY", "new", "10")
	for _, args := range [][]string{
		{"INCRBY", "missing", "x"}, {"DECRBY", "missing", "-9223372036854775808"},
		{"GETDEL"}, {"GETDEL", "new", "extra"}, {"GETEX"},
		{"INCRBY", "new"}, {"DECRBY", "new", "1", "extra"},
	} {
		if reply := s.Execute(args); !strings.HasPrefix(reply, "-ERR ") {
			t.Fatal(reply)
		}
	}
	requireReply(t, s, resp.Integer(1), "DBSIZE")
	requireReply(t, s, resp.Bulk("-10"), "GET", "new")
}

func TestConcurrentCounterDeltas(t *testing.T) {
	s := NewStore()
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				s.Execute([]string{"INCRBY", "count", "3"})
				s.Execute([]string{"DECRBY", "count", "1"})
			}
		}()
	}
	wg.Wait()
	requireReply(t, s, resp.Bulk("4000"), "GET", "count")
}

func TestNewCommandsSurviveSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	s := openTestStore(t, path)
	requireReply(t, s, resp.Simple("OK"), "MSET", "session", "data", "token", "secret", "count", "1", "far", "future")
	requireReply(t, s, resp.Bulk("data"), "GETEX", "session", "EX", "600")
	deadline := s.data["session"].expires
	requireReply(t, s, resp.Bulk("secret"), "GETDEL", "token")
	requireReply(t, s, resp.Integer(42), "INCRBY", "count", "41")
	requireReply(t, s, resp.Bulk("future"), "GETEX", "far", "PXAT", "253402300799999")
	requireReply(t, s, resp.Simple("OK"), "SAVE")
	restored := openTestStore(t, path)
	requireReply(t, restored, resp.Bulk("data"), "GET", "session")
	requireReply(t, restored, resp.NullBulk, "GET", "token")
	requireReply(t, restored, resp.Bulk("42"), "GET", "count")
	requireReply(t, restored, resp.Bulk("future"), "GET", "far")
	if !restored.data["session"].expires.Equal(deadline) {
		t.Fatal("expiry changed on restart")
	}
}
