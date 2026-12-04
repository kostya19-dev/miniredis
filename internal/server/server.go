package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"miniredis/internal/resp"
	"miniredis/internal/store"
)

// Serve owns the listener and closes active connections when ctx is cancelled.
func Serve(ctx context.Context, listener net.Listener, db *store.Store) error {
	return ServeLimit(ctx, listener, db, 0)
}

func ServeLimit(ctx context.Context, listener net.Listener, db *store.Store, maxClients int) error {
	var slots chan struct{}
	if maxClients > 0 {
		slots = make(chan struct{}, maxClients)
	}
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer workers.Wait()
	defer cancel()
	defer listener.Close()
	workers.Add(1)
	go func() {
		defer workers.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				listener.Close()
				return
			case <-ticker.C:
				db.Sweep()
			}
		}
	}()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if slots != nil {
			select {
			case slots <- struct{}{}:
			default:
				conn.SetWriteDeadline(time.Now().Add(time.Second))
				io.WriteString(conn, resp.Error("max number of clients reached"))
				conn.Close()
				continue
			}
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			if slots != nil {
				defer func() { <-slots }()
			}
			done := make(chan struct{})
			watcherDone := make(chan struct{})
			go func() {
				defer close(watcherDone)
				select {
				case <-ctx.Done():
					conn.Close()
				case <-done:
				}
			}()
			handle(conn, db)
			close(done)
			<-watcherDone
		}()
	}
}

func handle(conn net.Conn, db *store.Store) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		conn.SetReadDeadline(time.Now().Add(5 * time.Minute))
		args, err := resp.ReadCommand(reader)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				io.WriteString(conn, resp.Error("protocol error"))
			}
			return
		}
		reply := db.Execute(args)
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.WriteString(conn, reply); err != nil {
			return
		}
	}
}
