package main

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/wake"
)

// hubListener drops every connection that does not come from the hub.
type hubListener struct {
	net.Listener
	peers *peerPolicy
}

func (l hubListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if remote := remoteAddrOf(conn); !l.peers.isHub(remote) {
			log.Printf("wake: rejected connection from %s", remote)
			_ = conn.Close()
			continue
		}
		return conn, nil
	}
}

// serveWake takes orders to wake machines in the network of this node.
func serveWake(client tunnelClient, peers *peerPolicy) (func(), error) {
	listener, err := client.ListenTCP(domain.NodeWakePort)
	if err != nil {
		return nil, err
	}
	server := &http.Server{Handler: wakeHandler(), ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	go func() {
		if err := server.Serve(hubListener{listener, peers}); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("wake: %v", err)
		}
	}()
	return func() { _ = server.Close() }, nil
}

func wakeHandler() http.Handler {
	mux := http.NewServeMux()
	handle := func(path string, act func(*http.Request, wake.Order) (wake.Answer, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var order wake.Order
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&order); err != nil {
				http.Error(w, "unreadable order", http.StatusBadRequest)
				return
			}
			answer, err := act(r, order)
			if err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(answer)
		})
	}
	handle("/wake", func(r *http.Request, order wake.Order) (wake.Answer, error) {
		answer, err := wake.Send(r.Context(), order)
		log.Printf("wake: packet for %s (%s), error: %v", order.MAC, order.Host, err)
		return answer, err
	})
	handle("/find", func(r *http.Request, order wake.Order) (wake.Answer, error) {
		return wake.Find(r.Context(), order.Host), nil
	})
	return mux
}
