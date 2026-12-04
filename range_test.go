package main

import (
	"strings"
	"testing"
)

func TestGetrange(t *testing.T) {
	s := NewStore()
	requireReply(t, s, bulk(""), "GETRANGE", "missing", "0", "-1")
	requireReply(t, s, simple("OK"), "SET", "key", "This is a string")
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
		requireReply(t, s, bulk(test.want), "GETRANGE", "key", test.start, test.end)
	}
	for _, args := range [][]string{{"GETRANGE", "key", "0"}, {"GETRANGE", "key", "a", "1"}, {"GETRANGE", "key", "0", "1.5"}} {
		if got := s.Execute(args); !strings.HasPrefix(got, "-ERR") {
			t.Fatalf("%q: %q", args, got)
		}
	}
}
