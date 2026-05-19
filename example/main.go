package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/alexjoedt/munin"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "server exited with an error: %v", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	conn, err := munin.Dial(ctx, "127.0.0.1:8080")
	if err != nil {
		return err
	}

	for ctx.Err() == nil {
		time.Sleep(time.Second * 5)
		_, _ = conn.Publish(ctx, "users.created", []byte(`{"email": "user@munin.com"}`))
		if !conn.IsConnected() {
			return fmt.Errorf("connection closed")
		}
	}

	return nil
}
