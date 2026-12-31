package acme

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	acmeproblem "github.com/mholt/acmez/v3/acme"

	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
)

const (
	retryBaseDelay     = 5 * time.Minute
	retryMaxDelay      = 24 * time.Hour
	recheckStep        = time.Minute
	recheckMaxDelay    = 10 * time.Minute
	renewedRecheckWait = time.Hour
)

// Failure says in plain words why a certificate was not issued. The code tells
// the dashboard which button helps.
type Failure struct {
	Code    string
	Message string
	// Local is true when the hub found the cause without asking the authority.
	// It can look again often without using up any limit.
	Local bool
	// Until is set when the authority named the time for the next attempt.
	Until time.Time
}

func (f *Failure) Error() string { return f.Message }

func (f *Failure) nextAttempt(failures int, now time.Time) time.Time {
	switch {
	case !f.Until.IsZero() && f.Until.After(now):
		return f.Until.Add(time.Minute).UTC()
	case f.Code == domain.CertificateFailureNotReachable:
		return now.Add(retryBaseDelay).UTC()
	case f.Local:
		return now.Add(min(time.Duration(failures)*recheckStep, recheckMaxDelay)).UTC()
	default:
		return now.Add(retryDelay(failures)).UTC()
	}
}

func retryDelay(failures int) time.Duration {
	delay := retryBaseDelay
	for i := 1; i < failures; i++ {
		delay *= 2
		if delay >= retryMaxDelay {
			return retryMaxDelay
		}
	}
	return delay
}

// nameError tells which name of a certificate an attempt failed for.
type nameError struct {
	name string
	err  error
}

func (e *nameError) Error() string { return e.name + ": " + e.err.Error() }
func (e *nameError) Unwrap() error { return e.err }

func classify(err error, item *domain.Certificate) *Failure {
	name := firstCertificateName(item)
	var failed *nameError
	if errors.As(err, &failed) {
		name = failed.name
	}
	var known *Failure
	if errors.As(err, &known) {
		return known
	}
	var provider *dnsprovider.Error
	if errors.As(err, &provider) {
		if provider.Unreachable {
			return &Failure{Code: domain.CertificateFailureProviderDown, Message: provider.Provider + " cannot be reached"}
		}
		return &Failure{Code: domain.CertificateFailureProviderRefused, Message: provider.Error()}
	}
	var problem acmeproblem.Problem
	if errors.As(err, &problem) {
		return classifyProblem(problem, item, name)
	}
	var network net.Error
	switch {
	case strings.Contains(err.Error(), "propagat"):
		return &Failure{Code: domain.CertificateFailureNotPropagated, Message: "The record was created at the DNS provider, but the name servers did not show it in time"}
	case strings.Contains(err.Error(), "could not determine zone"):
		return &Failure{Code: domain.CertificateFailureNoRecord, Message: "No name server is responsible for " + name + ". Is the domain registered?"}
	case errors.Is(err, context.DeadlineExceeded):
		return &Failure{Code: domain.CertificateFailureOther, Message: "It took too long"}
	case errors.As(err, &network):
		return &Failure{Code: domain.CertificateFailureIssuerDown, Message: "The certificate authority cannot be reached: " + network.Error()}
	default:
		return &Failure{Code: domain.CertificateFailureOther, Message: cause(err).Error()}
	}
}

// cause leaves out what the libraries put in front, the log has all of it.
func cause(err error) error {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err
		}
		err = inner
	}
}

func classifyProblem(problem acmeproblem.Problem, item *domain.Certificate, name string) *Failure {
	detail := problem.Detail
	for _, sub := range problem.Subproblems {
		detail += ". " + sub.Detail
	}
	overDNS := item.ChallengeType == domain.CertificateChallengeDNS01
	failure := &Failure{Code: domain.CertificateFailureOther, Message: detail}
	switch problem.Type {
	case acmeproblem.ProblemTypeRateLimited:
		failure.Code = domain.CertificateFailureRateLimited
		failure.Until = retryAfter(detail)
	case acmeproblem.ProblemTypeCAA:
		failure.Code = domain.CertificateFailureCAA
	case acmeproblem.ProblemTypeRejectedIdentifier, acmeproblem.ProblemTypeUnsupportedIdentifier:
		failure.Code = domain.CertificateFailureNameRefused
	case acmeproblem.ProblemTypeInvalidContact, acmeproblem.ProblemTypeUnsupportedContact:
		failure.Code = domain.CertificateFailureEmailRefused
	case acmeproblem.ProblemTypeServerInternal:
		failure.Code = domain.CertificateFailureIssuerDown
	case acmeproblem.ProblemTypeConnection, acmeproblem.ProblemTypeTLS:
		failure.Code = domain.CertificateFailureNotReachable
		failure.Message = "Let's Encrypt got no answer for " + name + ". Port 80 has to be open in the firewall and forwarded by the router"
	case acmeproblem.ProblemTypeUnauthorized, acmeproblem.ProblemTypeIncorrectResponse:
		failure.Code = domain.CertificateFailureNotPropagated
		if !overDNS {
			failure.Code = domain.CertificateFailurePointsElsewhere
			failure.Message = "Another server answered when Let's Encrypt asked for " + name
		}
	case acmeproblem.ProblemTypeDNS:
		failure.Code = domain.CertificateFailureNotPropagated
		if !overDNS {
			failure.Code = domain.CertificateFailureNoRecord
			failure.Message = "Let's Encrypt found no DNS record for " + name
		}
	}
	return failure
}

var retryAfterPattern = regexp.MustCompile(`retry after (\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2})`)

// Let's Encrypt names the end of a limit only in its text.
func retryAfter(detail string) time.Time {
	match := retryAfterPattern.FindStringSubmatch(detail)
	if match == nil {
		return time.Time{}
	}
	value, err := time.Parse(time.DateTime, match[1])
	if err != nil {
		return time.Time{}
	}
	return value
}

func localFailure(code, format string, values ...any) *Failure {
	return &Failure{Code: code, Message: fmt.Sprintf(format, values...), Local: true}
}
