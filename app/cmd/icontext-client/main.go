package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"icontext/internal/clientapp"
	"icontext/internal/headless"
)

func main() {
	err := run()
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	if updateHelperRequested(os.Args[1:]) {
		return runUpdateHelper(os.Args[1:])
	}
	if headless.Requested(os.Args[1:]) {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return headless.RunClient(ctx, os.Args[1:], os.Stderr, clientapp.Options{})
	}
	return runClientGUI(os.Args[1:], os.Stderr)
}

func updateHelperRequested(args []string) bool {
	for _, argument := range args {
		if argument == "-update-helper" || argument == "--update-helper" || argument == "-update-helper=true" || argument == "--update-helper=true" {
			return true
		}
	}
	return false
}
