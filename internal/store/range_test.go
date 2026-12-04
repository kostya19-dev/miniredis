package store

import (
	"strings"
	"testing"

	"miniredis/internal/resp"
)

func TestGetrange(t *testing.T) {
	s := NewStore()
	requireReply(t, s, resp.Bulk(""), "GETRANGE", "missing", "0", "-1")
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "This is a string")
	for _, test := range []struct{ start, end, want string }{
		{"0", "3", "This"},
		{"-3", "-1", "ing"},
		{"0", "-1", "This is a string"},
		{"10", "100", "string"},
		{"-100", "3", "This"},
		{"5", "2", ""},
		{"-1", "-5", ""},
		{"20", "30", ""},
	} {
		requireReply(t, s, resp.Bulk(test.want), "GETRANGE", "key", test.start, test.end)
	}
	for _, args := range [][]string{{"GETRANGE", "key", "0"}, {"GETRANGE", "key", "a", "1"}, {"GETRANGE", "key", "0", "1.5"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
}

func TestSetrange(t *testing.T) {
	s := NewStore()
	requireReply(t, s, resp.Simple("OK"), "SET", "key", "Hello World", "EX", "100")
	requireReply(t, s, resp.Integer(11), "SETRANGE", "key", "6", "Redis")
	requireReply(t, s, resp.Bulk("Hello Redis"), "GET", "key")
	requireReply(t, s, resp.Integer(100), "TTL", "key")
	requireReply(t, s, resp.Integer(3), "SETRANGE", "padded", "2", "x")
	requireReply(t, s, resp.Bulk("\x00\x00x"), "GET", "padded")
	requireReply(t, s, resp.Integer(0), "SETRANGE", "empty", "5", "")
	requireReply(t, s, resp.Integer(0), "EXISTS", "empty")
	requireReply(t, s, resp.Integer(11), "SETRANGE", "key", "100", "")
	for _, args := range [][]string{
		{"SETRANGE", "key", "-1", "x"}, {"SETRANGE", "key", "one", "x"}, {"SETRANGE", "key", "67108864", "x"}, {"SETRANGE", "key", "1"},
	} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
	requireReply(t, s, resp.Bulk("Hello Redis"), "GET", "key")
}
