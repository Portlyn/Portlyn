//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
)

func runService(run func(context.Context, []string) error) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return run(ctx, os.Args[1:])
}

func runServiceCommand([]string) error {
	return errors.New("only available on Windows; use the install script of your hub here")
}
