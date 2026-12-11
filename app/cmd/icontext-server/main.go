package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"icontext/cmd/icontext-server/serverui"
	"icontext/internal/headless"
	"icontext/internal/serverapp"
)

func main() {
	err := run()
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	if headless.Requested(os.Args[1:]) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return headless.RunServer(ctx, os.Args[1:], os.Stderr, serverapp.Options{})
	}
	return serverui.Run(os.Args[1:], os.Stderr)
}
