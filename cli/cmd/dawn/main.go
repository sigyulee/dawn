package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"dawn.local/dawn/cli/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := app.New(os.Stdout, os.Stderr).Run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
