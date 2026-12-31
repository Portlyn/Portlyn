package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSecretHeadersAreOnlyStored(t *testing.T) {
	settings := ServiceDelivery{RequestHeaders: []HeaderRule{
		{Name: "Authorization", Value: "Basic c2VjcmV0"},
		{Name: "X-Auth-User", Value: "{user_email}"},
		{Name: "X-Theme", Value: "dark"},
	}}
	shown, err := json.Marshal(Service{Delivery: settings})
	if err != nil {
		t.Fatal(err)
	}
	if text := string(shown); strings.Contains(text, "c2VjcmV0") || !strings.Contains(text, `"hidden":true`) || !strings.Contains(text, "dark") || !strings.Contains(text, "{user_email}") {
		t.Errorf("shown as %s", text)
	}
	stored, err := settings.Value()
	if err != nil {
		t.Fatal(err)
	}
	var loaded ServiceDelivery
	if err := loaded.Scan(stored); err != nil || loaded.RequestHeaders[0].Value != "Basic c2VjcmV0" {
		t.Fatalf("%+v %v", loaded, err)
	}
	sent := ServiceDelivery{RequestHeaders: []HeaderRule{{Name: "authorization", Hidden: true}, {Name: "X-Token", Hidden: true}}}
	sent.KeepSecrets(loaded)
	if sent.RequestHeaders[0].Value != "Basic c2VjcmV0" || sent.RequestHeaders[1].Value != "" || sent.RequestHeaders[0].Hidden {
		t.Errorf("merged to %+v", sent.RequestHeaders)
	}
	for _, empty := range []any{nil, "", "{}", []byte("{}")} {
		if err := loaded.Scan(empty); err != nil || loaded.RequestHeaders != nil {
			t.Errorf("%v: %+v %v", empty, loaded, err)
		}
	}
}
