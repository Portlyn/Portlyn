package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"
)

var version = "dev-agent"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "update":
			if err := runUpdate(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "update:", err)
				os.Exit(1)
			}
			return
		case "verify-release":
			if err := runVerifyRelease(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "verify-release:", err)
				os.Exit(1)
			}
			return
		case "service":
			if err := runServiceCommand(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "service:", err)
				os.Exit(1)
			}
			return
		case "version", "--version", "-v":
			fmt.Println("portlyn-nodeagent", version)
			return
		}
	}
	if err := runService(run); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("portlyn-nodeagent", flag.ExitOnError)
	apiBase := fs.String("api", "https://localhost", "api base url")
	token := fs.String("token", "", "enrollment token (only needed on first run; prefer --token-file)")
	tokenFile := fs.String("token-file", "", "file holding the enrollment token; systemd credentials are picked up automatically")
	name := fs.String("name", "", "node name used during enrollment (default: hostname)")
	description := fs.String("description", "", "node description used during enrollment")
	versionFlag := fs.String("version", version, "node version")
	interval := fs.Duration("interval", 30*time.Second, "heartbeat interval")
	targetInterval := fs.Duration("target-interval", 60*time.Second, "tunnel target refresh interval")
	statePath := fs.String("state", "", "path to the agent state file")
	insecureSkipVerify := fs.Bool("insecure-skip-verify", false, "skip tls verification (development only)")
	_ = fs.Parse(args)

	if *insecureSkipVerify && strings.TrimSpace(os.Getenv("PORTLYN_AGENT_ALLOW_INSECURE")) != "1" {
		return errors.New("--insecure-skip-verify requires PORTLYN_AGENT_ALLOW_INSECURE=1; refusing to disable TLS verification")
	}
	path := strings.TrimSpace(*statePath)
	if path == "" {
		var err error
		if path, err = defaultStatePath(); err != nil {
			return fmt.Errorf("resolve state path: %w", err)
		}
	}
	state, err := loadState(path)
	if err != nil {
		return fmt.Errorf("load state: %w", err)
	}
	if *name == "" {
		if *name, err = os.Hostname(); err != nil {
			*name = "node"
		}
	}
	api := strings.TrimRight(strings.TrimSpace(*apiBase), "/")
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: *insecureSkipVerify}
	a := &agent{
		hub:         &hubClient{http: &http.Client{Timeout: 15 * time.Second, Transport: transport}, api: api},
		hubLog:      hubLog{api: api},
		name:        *name,
		description: *description,
		version:     *versionFlag,
		token:       func() (string, error) { return resolveEnrollmentToken(*token, *tokenFile) },
		store:       func(next *agentState) error { return saveState(path, next) },
		retryStart:  enrollRetryStart,
		state:       state,
		peers:       &peerPolicy{},
		commands:    make(chan string, 4),
	}
	return a.run(ctx, *interval, *targetInterval)
}

func parseCIDRs(values []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil {
			log.Printf("skip invalid subnet %q: %v", value, err)
			continue
		}
		out = append(out, prefix)
	}
	return out
}
