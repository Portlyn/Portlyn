package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
)

var waitingTransport = &http.Transport{
	DialContext: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("the node has not connected yet")
	},
}
