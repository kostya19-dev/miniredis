package server

import (
	"context"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"miniredis/internal/store"
)

func TestRedisCLI(t *testing.T) {
	cli, err := exec.LookPath("redis-cli")
	if err != nil {
		t.Skip("redis-cli is not installed")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, listener, store.NewStore()) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"PING"}, "PONG"},
		{[]string{"SET", "counter", "41"}, "OK"},
		{[]string{"INCR", "counter"}, "42"},
		{[]string{"GET", "counter"}, "42"},
		{[]string{"INCRBY", "counter", "8"}, "50"},
		{[]string{"DECRBY", "counter", "5"}, "45"},
		{[]string{"GETEX", "counter", "EX", "60"}, "45"},
		{[]string{"GETEX", "counter", "PERSIST"}, "45"},
		{[]string{"SET", "token", "once"}, "OK"},
		{[]string{"GETDEL", "token"}, "once"},
		{[]string{"GETDEL", "token"}, ""},
		{[]string{"EXPIRE", "counter", "60"}, "1"},
		{[]string{"PERSIST", "counter"}, "1"},
		{[]string{"TTL", "counter"}, "-1"},
		{[]string{"DEL", "counter"}, "1"},
		{[]string{"DBSIZE"}, "0"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, "_"), func(t *testing.T) {
			commandCtx, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			args := append([]string{"-2", "-h", "127.0.0.1", "-p", port, "--raw"}, tc.args...)
			out, err := exec.CommandContext(commandCtx, cli, args...).CombinedOutput()
			if err != nil || strings.TrimSpace(string(out)) != tc.want {
				t.Fatalf("redis-cli: %q, %v; want %q", out, err, tc.want)
			}
		})
	}
}
