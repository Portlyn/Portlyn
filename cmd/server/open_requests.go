package main

import (
	"context"
	"net"
	"time"
)

const lastRequests = 5 * time.Second

// requestsUntil lets open requests go on for a moment after stop. A download or
// an event stream would otherwise hold up the end until Docker kills the hub.
func requestsUntil(stop context.Context, grace time.Duration) func(net.Listener) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	context.AfterFunc(stop, func() { time.AfterFunc(grace, cancel) })
	return func(net.Listener) context.Context { return ctx }
}
