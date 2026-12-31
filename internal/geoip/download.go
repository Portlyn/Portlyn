package geoip

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// What can go wrong, as the dashboard shows it.
const (
	ProblemUnreachable = "unreachable"
	ProblemMissing     = "missing"
	ProblemChecksum    = "checksum"
	ProblemInvalid     = "invalid"
	ProblemDisk        = "disk"
	ProblemOwnFile     = "file"
)

// Problem is why the last attempt failed.
type Problem struct {
	Code string
	Host string
	err  error
}

func (p *Problem) Error() string {
	if p.Host == "" {
		return p.Code + ": " + p.err.Error()
	}
	return p.Code + ": " + p.Host + ": " + p.err.Error()
}

func (p *Problem) Unwrap() error { return p.err }

// sources are the addresses of the files. Months are part of the name of the
// fallback, %s stands for one like 2026-12.
type sources struct {
	primary  map[Kind]string
	checksum map[Kind]string
	fallback map[Kind]string
}

const ipLocationDB = "https://github.com/sapics/ip-location-db/releases/download/"

var defaultSources = sources{
	primary: map[Kind]string{
		Country: ipLocationDB + "latest/user-country.mmdb",
		ASN:     ipLocationDB + "latest/origin-asn.mmdb",
	},
	checksum: map[Kind]string{
		Country: ipLocationDB + "checksum/user-country.mmdb.sha256",
		ASN:     ipLocationDB + "checksum/origin-asn.mmdb.sha256",
	},
	fallback: map[Kind]string{
		Country: "https://download.db-ip.com/free/dbip-country-lite-%s.mmdb.gz",
		ASN:     "https://download.db-ip.com/free/dbip-asn-lite-%s.mmdb.gz",
	},
}

func newClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Minute,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			ForceAttemptHTTP2:     true,
			DisableKeepAlives:     true,
		},
		CheckRedirect: onlyHTTPS,
	}
}

func onlyHTTPS(request *http.Request, via []*http.Request) error {
	if request.URL.Scheme != "https" {
		return errors.New("redirect to an address without https")
	}
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	return nil
}

// get never puts the address into its errors, redirects carry signatures.
func (u *Updater) get(ctx context.Context, address string) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	host := request.URL.Hostname()
	request.Header.Set("User-Agent", "portlyn")
	response, err := u.opts.Client.Do(request)
	if err != nil {
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return nil, &Problem{Code: ProblemUnreachable, Host: host, err: err}
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		code := ProblemUnreachable
		if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone {
			code = ProblemMissing
		}
		return nil, &Problem{Code: code, Host: host, err: fmt.Errorf("answered %d", response.StatusCode)}
	}
	return response.Body, nil
}

func (u *Updater) checksum(ctx context.Context, address string) (string, error) {
	body, err := u.get(ctx, address)
	if err != nil {
		return "", err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, 1<<10))
	if err != nil {
		return "", &Problem{Code: ProblemUnreachable, Host: hostOf(address), err: err}
	}
	sum, _, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
	if decoded, err := hex.DecodeString(sum); err != nil || len(decoded) != sha256.Size {
		return "", &Problem{Code: ProblemChecksum, Host: hostOf(address), err: errors.New("the answer is not a checksum")}
	}
	return strings.ToLower(sum), nil
}

// download writes the unpacked file next to its later place and returns the
// name and the hash. The caller removes the file unless it was moved.
func (u *Updater) download(ctx context.Context, address string) (path, sum string, err error) {
	body, err := u.get(ctx, address)
	if err != nil {
		return "", "", err
	}
	defer body.Close()
	var content io.Reader = &network{reader: body, host: hostOf(address)}
	if strings.HasSuffix(address, ".gz") {
		unpacked, err := gzip.NewReader(content)
		if err != nil {
			return "", "", asProblem(err, ProblemInvalid)
		}
		content = unpacked
	}
	return u.write(content)
}

// write stores at most maxFileBytes, a small archive can unpack to anything.
func (u *Updater) write(content io.Reader) (path, sum string, err error) {
	if err := os.MkdirAll(u.opts.Dir, 0o750); err != nil {
		return "", "", &Problem{Code: ProblemDisk, err: err}
	}
	target, err := os.CreateTemp(u.opts.Dir, "download-*")
	if err != nil {
		return "", "", &Problem{Code: ProblemDisk, err: err}
	}
	defer func() {
		_ = target.Close()
		if err != nil {
			_ = os.Remove(target.Name())
		}
	}()
	hash := sha256.New()
	limited := &io.LimitedReader{R: content, N: maxFileBytes + 1}
	source := &reads{reader: limited}
	if _, err := io.Copy(io.MultiWriter(target, hash), source); err != nil {
		if source.err != nil {
			return "", "", asProblem(source.err, ProblemInvalid)
		}
		return "", "", &Problem{Code: ProblemDisk, err: err}
	}
	if limited.N <= 0 {
		return "", "", &Problem{Code: ProblemInvalid, err: errTooLarge}
	}
	if err := target.Sync(); err != nil {
		return "", "", &Problem{Code: ProblemDisk, err: err}
	}
	return target.Name(), hex.EncodeToString(hash.Sum(nil)), nil
}

// network marks errors of the connection, so that they are not mistaken for a
// damaged archive.
type network struct {
	reader io.Reader
	host   string
}

func (n *network) Read(p []byte) (int, error) {
	count, err := n.reader.Read(p)
	if err != nil && err != io.EOF {
		err = &Problem{Code: ProblemUnreachable, Host: n.host, err: err}
	}
	return count, err
}

// reads remembers that reading failed and not writing.
type reads struct {
	reader io.Reader
	err    error
}

func (r *reads) Read(p []byte) (int, error) {
	count, err := r.reader.Read(p)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return count, err
}

func asProblem(err error, code string) *Problem {
	var known *Problem
	if errors.As(err, &known) {
		return known
	}
	return &Problem{Code: code, err: err}
}

func hostOf(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}
