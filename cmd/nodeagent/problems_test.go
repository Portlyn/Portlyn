package main

import (
	"bytes"
	"context"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDescribe(t *testing.T) {
	answer := func(status int, code string) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { answerError(w, status, code) }))
		t.Cleanup(srv.Close)
		return srv
	}
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	defer untrusted.Close()
	untrusted.Config.ErrorLog = log.New(new(bytes.Buffer), "", 0)
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	closed, _ := net.Listen("tcp", "127.0.0.1:0")
	_ = closed.Close()
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()

	for api, want := range map[string]string{
		"https://portlyn.invalid":                               "the name portlyn.invalid",
		untrusted.URL:                                           "certificate is not trusted",
		"http://" + silent.Addr().String():                      "no answer",
		"http://" + closed.Addr().String():                      "refused",
		"https" + strings.TrimPrefix(plain.URL, "http"):         "does not speak HTTPS",
		answer(http.StatusUpgradeRequired, "insecure").URL:      "only over HTTPS",
		answer(http.StatusPreconditionFailed, "tunnel_off").URL: "tunnel is switched off",
		answer(http.StatusBadGateway, "").URL:                   "502 Bad Gateway",
		answer(http.StatusBadRequest, "name is missing").URL:    `it says "name is missing"`,
		answer(http.StatusTooManyRequests, "rate_limited").URL:  "too many requests",
		answer(http.StatusConflict, "pool_exhausted").URL:       "no free address",
	} {
		timeout := 10 * time.Second
		if want == "no answer" {
			timeout = 300 * time.Millisecond
		}
		client := &hubClient{http: &http.Client{Timeout: timeout}, api: api}
		err := client.heartbeat(context.Background(), &agentState{NodeID: 1}, heartbeatPayload{}, false)
		if err == nil || !strings.Contains(describe(err), want) {
			t.Errorf("%s: %q does not contain %q", api, describe(err), want)
		}
	}
}

func TestHubLogSaysThingsOnce(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(log.Default().Writer())
	hub := hubLog{api: "https://hub.example.com"}
	hub.answered()
	for range 3 {
		hub.failed(&net.DNSError{Name: "hub.example.com", IsNotFound: true})
	}
	hub.failed(&statusError{code: http.StatusBadGateway})
	hub.answered()
	hub.answered()
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "the name hub.example.com does not exist") || !strings.Contains(lines[2], "answers again") {
		t.Fatalf("logged:\n%s", out.String())
	}
}
