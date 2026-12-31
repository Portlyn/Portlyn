package http

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

func TestTextNobodyCanMean(t *testing.T) {
	api := newRulesServer(t)
	for path, bodies := range map[string][]string{
		"/groups": {`{"name":"a\u0000b"}`, `{"name":"  "}`, `{"name":"a\nb"}`, `{"name":"Family","description":"a\u0007"}`, `{"name":"Family","descr\u0000":"a"}`},
		"/users":  {`{"email":"a\u0000@example.com","password":"StrongPass123!","role":"viewer"}`},
		"/service-groups": {
			`{"name":"\u00a0"}`,
			`{"name":"Media","access_rules":[{"name":"x\u001b[31m","action":"deny","paths":["/a"]}]}`,
			`{"name":"Media","access_rules":[{"action":"deny","paths":["/a\u0000"]}]}`,
		},
	} {
		for _, body := range bodies {
			var answer struct {
				Error struct{ Code, Message string }
			}
			if status := api.call(http.MethodPost, path, body, &answer); status != http.StatusBadRequest || answer.Error.Code != "validation_error" || !strings.Contains(answer.Error.Message, "must not") {
				t.Errorf("%s %s: %d %+v", path, body, status, answer.Error)
			}
		}
	}
	if status := api.call(http.MethodPost, "/groups", `{"name":"Familie Müller","description":"two\nlines"}`, nil); status != http.StatusCreated {
		t.Errorf("ordinary text: %d", status)
	}
}

func TestTextIsReadOnceAndNotTooDeep(t *testing.T) {
	read := func(body string, target any) error {
		return decodeStrictJSON(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), target)
	}
	if err := read(strings.Repeat("[", 1<<20), &struct{}{}); err == nil {
		t.Error("a million brackets are fine")
	}
	if err := read("", &struct{}{}); err != io.EOF {
		t.Errorf("no body: %v", err)
	}
	var report domain.ContainerReport
	if err := read(`{"containers":[{"name":" "}],"error":"a\u0000"}`, &report); err != nil || len(report.Containers) != 1 {
		t.Errorf("a report of a node: %v", err)
	}
}
