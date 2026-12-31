package main

import "testing"

func TestOwnAPIURL(t *testing.T) {
	for listen, want := range map[string]string{
		":8080":            "http://127.0.0.1:8080",
		"0.0.0.0:9000":     "http://127.0.0.1:9000",
		"[::]:9000":        "http://127.0.0.1:9000",
		"192.168.1.5:8080": "http://192.168.1.5:8080",
		"localhost:18080":  "http://localhost:18080",
		"not an address":   "http://127.0.0.1:8080",
	} {
		if got := ownAPIURL(listen); got != want {
			t.Errorf("%q: %s, want %s", listen, got, want)
		}
	}
}
