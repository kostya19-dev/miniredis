package main

import (
	"testing"
	"time"
)

func TestGlobMatch(t *testing.T) {
	for _, test := range []struct {
		pattern, value string
		want           bool
	}{
		{"*", "", true},
		{"user:*", "user:42", true},
		{"user:*", "users", false},
		{"h?llo", "hello", true},
		{"h?llo", "hllo", false},
		{"h[ae]llo", "hallo", true},
		{"h[ae]llo", "hillo", false},
		{"h[^e]llo", "hallo", true},
		{"h[^e]llo", "hello", false},
		{"h[a-c]llo", "hbllo", true},
		{"h[c-a]llo", "hbllo", true},
		{"h[a-c]llo", "hdllo", false},
		{`h\*llo`, "h*llo", true},
		{`h\*llo`, "hello", false},
		{"a**b*c", "axxbyyc", true},
		{"a*b", "acbd", false},
	} {
		if got := globMatch(test.pattern, test.value); got != test.want {
			t.Fatalf("%q ~ %q: %v", test.pattern, test.value, got)
		}
	}
}

func TestKeys(t *testing.T) {
	s := NewStore()
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	requireReply(t, s, "*0\r\n", "KEYS", "*")
	requireReply(t, s, simple("OK"), "MSET", "user:2", "b", "user:1", "a", "order:1", "c")
	requireReply(t, s, simple("OK"), "SET", "user:3", "d", "PX", "10")
	requireReply(t, s, "*3\r\n"+bulk("user:1")+bulk("user:2")+bulk("user:3"), "KEYS", "user:*")
	now = now.Add(time.Second)
	requireReply(t, s, "*2\r\n"+bulk("user:1")+bulk("user:2"), "KEYS", "user:?")
	requireReply(t, s, "*1\r\n"+bulk("order:1"), "KEYS", "o*")
	requireReply(t, s, integer(3), "DBSIZE")
	requireReply(t, s, failure("wrong number of arguments for 'keys' command"), "KEYS")
}
