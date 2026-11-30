package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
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
	requireReply(t, s, bulk("hello\r\nworld\x00"), "ECHO", "hello\r\nworld\x00")
	requireReply(t, s, nullBulk, "GET", "missing")
	requireReply(t, s, "+OK\r\n", "SET", "x", "41")
	requireReply(t, s, ":42\r\n", "INCR", "x")
	requireReply(t, s, ":41\r\n", "DECR", "x")
	requireReply(t, s, bulk("41"), "GET", "x")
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
	requireReply(t, s, nullBulk, "GET", "x") // exact expiration boundary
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
		requireReply(t, s, bulk(value), "GET", "x")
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
	requireReply(t, s, bulk("2000"), "GET", "counter")
}
func request(args ...string) string {
	out := fmt.Sprintf("*%d\r\n", len(args))
	for _, arg := range args {
		out += bulk(arg)
	}
	return out
}
func TestBinaryAndPipelinedProtocol(t *testing.T) {
	value := "a\x00\r\n雪"
	r := bufio.NewReader(strings.NewReader(request("SET", "x", value) + request("GET", "x")))
	args, err := readCommand(r)
	if err != nil || len(args) != 3 || args[2] != value {
		t.Fatalf("%q %v", args, err)
	}
	args, err = readCommand(r)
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
		if _, err := readCommand(bufio.NewReader(strings.NewReader(raw))); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	// Two valid individual values may still exceed the aggregate limit.
	raw := "*2\r\n" + bulk(strings.Repeat("a", maxRequestBytes)) + "$1\r\nx\r\n"
	if _, err := readCommand(bufio.NewReader(strings.NewReader(raw))); err == nil {
		t.Fatal("aggregate limit ignored")
	}
}
func TestTCPFragmentationPipelineAndShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, listener, NewStore()) }()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	raw := request("SET", "name", "value") + request("GET", "name") + request("PING")
	// Fragmentation must not be interpreted as separate requests.
	for i := range raw {
		if _, err = conn.Write([]byte{raw[i]}); err != nil {
			t.Fatal(err)
		}
	}
	want := simple("OK") + bulk("value") + simple("PONG")
	got := make([]byte, len(want))
	if _, err = io.ReadFull(conn, got); err != nil || string(got) != want {
		t.Fatalf("%q %v", got, err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown blocked with an idle client")
	}
}
func TestInlineCommands(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("\r\n  \nSET  key\tvalue\r\nGET key\n" + request("PING") + "ping"))
	for _, want := range [][]string{{"SET", "key", "value"}, {"GET", "key"}, {"PING"}} {
		args, err := readCommand(r)
		if err != nil || strings.Join(args, " ") != strings.Join(want, " ") {
			t.Fatalf("got %q %v, want %q", args, err, want)
		}
	}
	if args, err := readCommand(r); err != io.EOF {
		t.Fatalf("unterminated line: %q %v", args, err)
	}
	long := strings.Repeat("a", 5000) + "\n"
	if _, err := readCommand(bufio.NewReader(strings.NewReader(long))); err == nil {
		t.Fatal("accepted oversized inline command")
	}
	server, client := net.Pipe()
	defer client.Close()
	go handle(server, NewStore())
	client.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(client, "SET greeting hello\r\nGET greeting\r\n")
	want := simple("OK") + bulk("hello")
	got := make([]byte, len(want))
	if _, err := io.ReadFull(client, got); err != nil || string(got) != want {
		t.Fatalf("%q %v", got, err)
	}
}
func TestMaxClients(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ServeLimit(ctx, listener, NewStore(), 1) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	addr := listener.Addr().String()
	ping := func(conn net.Conn) string {
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		io.WriteString(conn, request("PING"))
		reply, _ := bufio.NewReader(conn).ReadString('\n')
		return reply
	}
	first, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	if got := ping(first); got != simple("PONG") {
		t.Fatalf("first client: %q", got)
	}
	second, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	second.SetDeadline(time.Now().Add(3 * time.Second))
	if got, err := io.ReadAll(second); string(got) != failure("max number of clients reached") {
		t.Fatalf("second client: %q %v", got, err)
	}
	second.Close()
	first.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		third, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		got := ping(third)
		third.Close()
		if got == simple("PONG") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("slot was not released: %q", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func TestProtocolErrorClosesConnection(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	done := make(chan struct{})
	go func() { handle(server, NewStore()); close(done) }()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(client, "*1\r\n$-1\r\n")
	response, err := io.ReadAll(client)
	if err != nil || string(response) != failure("protocol error") {
		t.Fatalf("%q %v", response, err)
	}
	<-done
}
