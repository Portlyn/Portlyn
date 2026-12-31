package main

import (
	"strings"
	"testing"

	apihttp "portlyn/internal/http"
	"portlyn/internal/setup"
)

func TestSetupResultIsCounted(t *testing.T) {
	change := apihttp.SetupChange{Action: "create", Section: setup.Domains, Kind: "domain", Name: "example.com"}
	for want, result := range map[string]*apihttp.SetupResult{
		"nothing to change\n": {},
		"1 change applied\n":  {Changes: []apihttp.SetupChange{change}},
		"2 changes applied\n": {Changes: []apihttp.SetupChange{change, change}},
	} {
		var out strings.Builder
		if printSetupResult(&out, result, false); !strings.HasSuffix(out.String(), want) {
			t.Errorf("got %q, want %q", out.String(), want)
		}
	}
}
