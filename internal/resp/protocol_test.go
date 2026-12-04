package resp

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"testing"
)

func request(args ...string) string {
	out := fmt.Sprintf("*%d\r\n", len(args))
	for _, arg := range args {
		out += Bulk(arg)
	}
	return out
}
func TestBinaryAndPipelinedProtocol(t *testing.T) {
	value := "a\x00\r\n雪"
	r := bufio.NewReader(strings.NewReader(request("SET", "x", value) + request("GET", "x")))
	args, err := ReadCommand(r)
	if err != nil || len(args) != 3 || args[2] != value {
		t.Fatalf("%q %v", args, err)
	}
	args, err = ReadCommand(r)
	if err != nil || args[0] != "GET" {
		t.Fatalf("%q %v", args, err)
	}
}
func TestProtocolRejectsBadFrames(t *testing.T) {
	for _, raw := range []string{
		"*0\r\n", "*-1\r\n", "*1025\r\n", "*1\n", "*1\r\n$-1\r\n",
		"*1\r\n$4194305\r\n", "*1\r\n$4\r\npingXX", "*1\r\n$5\r\nping",
		"*" + strings.Repeat("9", 5000) + "\r\n",
	} {
		if _, err := ReadCommand(bufio.NewReader(strings.NewReader(raw))); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	// Two valid individual values may still exceed the aggregate limit.
	raw := "*2\r\n" + Bulk(strings.Repeat("a", maxRequestBytes)) + "$1\r\nx\r\n"
	if _, err := ReadCommand(bufio.NewReader(strings.NewReader(raw))); err == nil {
		t.Fatal("aggregate limit ignored")
	}
}
func TestInlineCommands(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("\r\n  \nSET  key\tvalue\r\nGET key\n" + request("PING") + "ping"))
	for _, want := range [][]string{{"SET", "key", "value"}, {"GET", "key"}, {"PING"}} {
		args, err := ReadCommand(r)
		if err != nil || strings.Join(args, " ") != strings.Join(want, " ") {
			t.Fatalf("got %q %v, want %q", args, err, want)
		}
	}
	if args, err := ReadCommand(r); err != io.EOF {
		t.Fatalf("unterminated line: %q %v", args, err)
	}
	long := strings.Repeat("a", 5000) + "\n"
	if _, err := ReadCommand(bufio.NewReader(strings.NewReader(long))); err == nil {
		t.Fatal("accepted oversized inline command")
	}
}
