package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"miniredis/internal/resp"
	"miniredis/internal/store"
)

func request(args ...string) string {
	out := fmt.Sprintf("*%d\r\n", len(args))
	for _, arg := range args {
		out += resp.Bulk(arg)
	}
	return out
}
func TestTCPFragmentationPipelineAndShutdown(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, listener, store.NewStore()) }()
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
	want := resp.Simple("OK") + resp.Bulk("value") + resp.Simple("PONG")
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
func TestInlineOverConnection(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	go handle(server, store.NewStore())
	client.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(client, "SET greeting hello\r\nGET greeting\r\n")
	want := resp.Simple("OK") + resp.Bulk("hello")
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
	go func() { done <- ServeLimit(ctx, listener, store.NewStore(), 1) }()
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
	if got := ping(first); got != resp.Simple("PONG") {
		t.Fatalf("first client: %q", got)
	}
	second, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	second.SetDeadline(time.Now().Add(3 * time.Second))
	if got, err := io.ReadAll(second); string(got) != resp.Error("max number of clients reached") {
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
		if got == resp.Simple("PONG") {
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
	go func() { handle(server, store.NewStore()); close(done) }()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	io.WriteString(client, "*1\r\n$-1\r\n")
	response, err := io.ReadAll(client)
	if err != nil || string(response) != resp.Error("protocol error") {
		t.Fatalf("%q %v", response, err)
	}
	<-done
}

func TestInlineQuotesPipelineAndProtocolError(t *testing.T) {
	s := store.NewStore()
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
	want := resp.Simple("OK") + resp.Bulk("hello world\x00") + resp.Error("protocol error")
	if err != nil || string(got) != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	<-done
	<-written
	if got := s.Execute([]string{"GET", "greeting"}); got != resp.Bulk("hello world\x00") {
		t.Fatalf("stored value: %q", got)
	}
}

func TestNewCommandsPipelineAndErrorRecovery(t *testing.T) {
	server, client := net.Pipe()
	defer client.Close()
	s := store.NewStore()
	done := make(chan struct{})
	go func() { handle(server, s); close(done) }()
	client.SetDeadline(time.Now().Add(3 * time.Second))
	commands := [][]string{
		{"SET", "key", "5"}, {"GETEX", "key", "EX", "100"},
		{"INCRBY", "key", "7"}, {"DECRBY", "key", "2"},
		{"INCRBY", "key", "bad"}, {"TTL", "key"},
		{"GETDEL", "key"}, {"GET", "key"},
	}
	raw := ""
	for _, cmd := range commands {
		raw += request(cmd...)
	}
	written := make(chan error, 1)
	go func() { _, err := io.WriteString(client, raw); written <- err }()
	want := resp.Simple("OK") + resp.Bulk("5") + resp.Integer(12) + resp.Integer(10) +
		resp.Error("value is not an integer or out of range") + resp.Integer(100) + resp.Bulk("10") + resp.NullBulk
	got := make([]byte, len(want))
	if _, err := io.ReadFull(bufio.NewReader(client), got); err != nil || string(got) != want {
		t.Fatalf("got %q, error %v; want %q", got, err, want)
	}
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	client.Close()
	<-done
}
