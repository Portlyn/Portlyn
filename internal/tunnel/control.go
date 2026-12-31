package tunnel

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	// ControlPort is where a node listens for the hub on its tunnel address. It
	// lies below the ports for services and port forwards.
	ControlPort = 18751

	// CommandRefresh tells a node to fetch its configuration again.
	CommandRefresh = "refresh"
	// CommandRemoved tells a node that it was deleted.
	CommandRemoved = "removed"

	controlTimeout   = 5 * time.Second
	maxControlLength = 64
)

// Tell sends a command to a node through the tunnel and waits until the node
// has taken it. Agents before 1.8 do not listen and refuse the connection.
func (s *Server) Tell(ctx context.Context, tunnelIP, command string) error {
	conn, err := s.DialContext(ctx, "tcp", net.JoinHostPort(tunnelIP, strconv.Itoa(ControlPort)))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(controlTimeout)
	}
	_ = conn.SetDeadline(deadline)
	if _, err := io.WriteString(conn, command+"\n"); err != nil {
		return err
	}
	reply, err := readControlLine(conn)
	if err != nil {
		return err
	}
	if reply != "ok" {
		return fmt.Errorf("tunnel: node answered %q", reply)
	}
	return nil
}

// ServeControl hands commands of the hub to handle until the listener closes.
func ServeControl(listener net.Listener, isHub func(netip.Addr) bool, handle func(command string)) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			remote, err := netip.ParseAddrPort(conn.RemoteAddr().String())
			if err != nil || !isHub(remote.Addr()) {
				log.Printf("control: rejected connection from %s", conn.RemoteAddr())
				return
			}
			_ = conn.SetDeadline(time.Now().Add(controlTimeout))
			command, err := readControlLine(conn)
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, "ok\n")
			handle(command)
		}()
	}
}

func readControlLine(conn io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(conn, maxControlLength)).ReadString('\n')
	return strings.TrimSpace(line), err
}
