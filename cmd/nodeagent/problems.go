package main

import (
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"syscall"
)

// hubLog writes one line when the hub cannot be reached and one when it
// answers again.
type hubLog struct {
	api     string
	problem string
}

func (l *hubLog) failed(err error) {
	problem := describe(err)
	if problem != l.problem {
		log.Printf("cannot reach the hub at %s: %s", l.api, problem)
	}
	l.problem = problem
}

func (l *hubLog) answered() {
	if l.problem != "" {
		log.Printf("the hub at %s answers again", l.api)
	}
	l.problem = ""
}

// describe names the reason in words that help on the machine of the node.
func describe(err error) string {
	if status, ok := errors.AsType[*statusError](err); ok {
		return describeStatus(status)
	}
	if dns, ok := errors.AsType[*net.DNSError](err); ok {
		if dns.IsNotFound {
			return fmt.Sprintf("the name %s does not exist", dns.Name)
		}
		return fmt.Sprintf("the name %s cannot be resolved, check the DNS server of this machine", dns.Name)
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return "its certificate is not trusted, maybe it is still waiting for a real one"
	}
	if name, ok := errors.AsType[x509.HostnameError](err); ok {
		return fmt.Sprintf("its certificate is not made for %s", name.Host)
	}
	if invalid, ok := errors.AsType[x509.CertificateInvalidError](err); ok && invalid.Reason == x509.Expired {
		return "its certificate has expired or the clock of this machine is wrong"
	}
	if errors.Is(err, http.ErrSchemeMismatch) {
		return "it does not speak HTTPS on this port"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "the connection was refused, nothing listens there"
	}
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH) {
		return "this machine has no route to it"
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return "no answer, a firewall may be in the way"
	}
	return err.Error()
}

func describeStatus(status *statusError) string {
	switch {
	case status.code == http.StatusUpgradeRequired:
		return "it accepts nodes only over HTTPS"
	case status.code == http.StatusPreconditionFailed:
		return "its tunnel is switched off, see Settings, Tunnel in the dashboard"
	case status.code == http.StatusTooManyRequests:
		return "it got too many requests from this address and pauses for some minutes"
	case status.reason == "pool_exhausted":
		return "its tunnel network has no free address left"
	case status.code >= 500:
		return fmt.Sprintf("it answers with an error, %d %s", status.code, http.StatusText(status.code))
	case status.message != "":
		return fmt.Sprintf("it says %q", status.message)
	default:
		return fmt.Sprintf("unexpected answer, %d %s", status.code, http.StatusText(status.code))
	}
}
