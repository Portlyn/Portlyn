package main

import (
	"net"
	"net/http"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

type loopbackClient struct{ listener net.Listener }

func (c *loopbackClient) ListenTCP(port int) (net.Listener, error) {
	if port != domain.NodeWakePort {
		return nil, net.ErrClosed
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	c.listener = listener
	return listener, err
}

func TestOnlyTheHubGivesWakeOrders(t *testing.T) {
	client, peers := &loopbackClient{}, &peerPolicy{}
	stop, err := serveWake(client, peers)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	order := func(body string) (int, error) {
		plain := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
		resp, err := plain.Post("http://"+client.listener.Addr().String()+"/wake", "application/json", strings.NewReader(body))
		if err != nil {
			return 0, err
		}
		return resp.StatusCode, resp.Body.Close()
	}
	peers.setHub("10.42.0.1")
	if code, err := order(`{"mac":"nas"}`); err == nil {
		t.Fatalf("a stranger got an answer: %d", code)
	}
	peers.setHub("127.0.0.1")
	if code, err := order(`{"mac":"nas"}`); err != nil || code != http.StatusUnprocessableEntity {
		t.Fatalf("%d %v", code, err)
	}
}
