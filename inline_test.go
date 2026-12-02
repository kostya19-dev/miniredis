package main

import (
	"bufio"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInlineQuotedArguments(t *testing.T) {
	cases := []struct {
		line string
		want []string
	}{
		{`SET greeting "hello world"`, []string{"SET", "greeting", "hello world"}},
		{`SET '' ""`, []string{"SET", "", ""}},
		{`ECHO 'it\'s a test'`, []string{"ECHO", "it's a test"}},
		{`ECHO "a\n\r\t\b\a\"\\\x00\xFf"`, []string{"ECHO", "a\n\r\t\b\a\"\\\x00\xff"}},
		{`ECHO 'literal\n\x41'`, []string{"ECHO", `literal\n\x41`}},
		{`ECHO "\q\xGG\x1"`, []string{"ECHO", "qxGGx1"}},
		{`ECHO prefix" with spaces"`, []string{"ECHO", "prefix with spaces"}},
		{"ECHO 雪\u00a0山", []string{"ECHO", "雪\u00a0山"}},
		{`ECHO unquoted\path`, []string{"ECHO", `unquoted\path`}},
	}
	for _, tc := range cases {
		t.Run(tc.line, func(t *testing.T) {
			r := bufio.NewReader(strings.NewReader(tc.line + "\r\n" + request("PING")))
			got, err := readCommand(r)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
			got, err = readCommand(r)
			if err != nil || !reflect.DeepEqual(got, []string{"PING"}) {
				t.Fatalf("next frame: %q, %v", got, err)
			}
		})
	}
}

func TestInlineRejectsMalformedQuotes(t *testing.T) {
	for _, line := range []string{`SET key "open`, `SET key 'open`, `SET key "a"b`, `SET key 'a'b`, `SET key "a\`, "SET key a\x00b"} {
		t.Run(line, func(t *testing.T) {
			if args, err := readCommand(bufio.NewReader(strings.NewReader(line + "\n"))); err == nil {
				t.Fatalf("accepted malformed command: %q", args)
			}
		})
	}
}

func TestInlineArgumentLimit(t *testing.T) {
	for _, count := range []int{maxArguments, maxArguments + 1} {
		r := bufio.NewReader(strings.NewReader(strings.Repeat(`"" `, count) + "\n"))
		args, err := readCommand(r)
		if count == maxArguments && (err != nil || len(args) != count) {
			t.Fatalf("valid argument count: %d, %v", len(args), err)
		}
		if count > maxArguments && err == nil {
			t.Fatal("accepted too many arguments")
		}
	}
}

func TestInlineQuotesPipelineAndProtocolError(t *testing.T) {
	s := NewStore()
	server, client := net.Pipe()
	defer client.Close()
	done := make(chan struct{})
	go func() { handle(server, s); close(done) }()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	raw := "SET greeting \"hello world\\x00\"\r\n" + request("GET", "greeting") +
		"SET greeting \"unterminated\r\n" + request("SET", "greeting", "bad")
	written := make(chan struct{})
	go func() { io.WriteString(client, raw); close(written) }()
	got, err := io.ReadAll(client)
	want := simple("OK") + bulk("hello world\x00") + failure("protocol error")
	if err != nil || string(got) != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	<-done
	<-written
	requireReply(t, s, bulk("hello world\x00"), "GET", "greeting")
}
