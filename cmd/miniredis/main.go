package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"miniredis/internal/server"
	"miniredis/internal/store"
)

func run(ctx context.Context, addr, path string, interval time.Duration, maxClients int) error {
	if interval < 0 {
		return errors.New("save-every must not be negative")
	}
	if maxClients < 0 {
		return errors.New("max-clients must not be negative")
	}
	db, err := store.OpenStore(path)
	if err != nil {
		return fmt.Errorf("load snapshot: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	autosaveCtx, cancel := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if path == "" || interval == 0 {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-autosaveCtx.Done():
				return
			case <-ticker.C:
				if err := db.SaveIfChanged(); err != nil {
					log.Printf("autosave failed: %v", err)
				}
			}
		}
	}()
	log.Printf("MiniRedis listening on %s (snapshot: %q)", listener.Addr(), path)
	serveErr := server.ServeLimit(ctx, listener, db, maxClients)
	cancel()
	<-finished
	if path != "" {
		if err := db.Save(); err != nil {
			return errors.Join(serveErr, fmt.Errorf("final save: %w", err))
		}
	}
	return serveErr
}

func main() {
	addr := flag.String("addr", "127.0.0.1:6380", "TCP listen address")
	path := flag.String("data", "data/snapshot.json", "snapshot path; empty disables persistence")
	interval := flag.Duration("save-every", 30*time.Second, "autosave interval; 0 disables periodic saves")
	maxClients := flag.Int("max-clients", 10000, "maximum simultaneous clients; 0 disables the limit")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *addr, *path, *interval, *maxClients); err != nil {
		log.Fatal(err)
	}
}
