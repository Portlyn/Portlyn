package locale

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var placeholder = regexp.MustCompile(`\{\w+\}`)

func TestEveryLanguageHasTheSameTexts(t *testing.T) {
	names := func(text string) []string {
		found := placeholder.FindAllString(text, -1)
		slices.Sort(found)
		return found
	}
	forbidden := "\u2013\u2014\u00b7\u2026\u2192\u201c\u201d\u201e\u2018\u2019"
	for language, messages := range texts {
		if len(messages) != len(texts[Fallback]) {
			t.Errorf("%s has %d texts, %s has %d", language, len(messages), Fallback, len(texts[Fallback]))
		}
		for key, text := range messages {
			if strings.TrimSpace(text) == "" || strings.ContainsAny(text, forbidden) {
				t.Errorf("%s: %s is empty or has special characters: %q", language, key, text)
			}
			if !slices.Equal(names(text), names(texts[Fallback][key])) {
				t.Errorf("%s: %s has other placeholders than %s", language, key, Fallback)
			}
		}
		for key := range texts[Fallback] {
			if messages[key] == "" {
				t.Errorf("%s lacks %s", language, key)
			}
		}
	}
}

// A call names its text with a plain string, so a typing error shows up here.
func TestEveryTextOfTheHubExists(t *testing.T) {
	calls := regexp.MustCompile(`(?:locale\.Text\([^,()]+(?:\([^()]*\))?, |\bsay\()"([^"]+)"`)
	found := 0
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, call := range calls.FindAllSubmatch(source, -1) {
			found++
			if _, ok := texts[Fallback][string(call[1])]; !ok {
				t.Errorf("%s uses %s, which is not in frontend/locales", path, call[1])
			}
		}
		return nil
	})
	if err != nil || found == 0 {
		t.Fatalf("%d calls found, %v", found, err)
	}
}

func TestOf(t *testing.T) {
	for header, want := range map[string]string{
		"":                                 "en",
		"de-AT,de;q=0.9,en;q=0.8":          "de",
		"ja, sv;q=0.9, fr-CH;q=0.8":        "fr",
		"en;q=0.5, pl;q=0.7":               "pl",
		"de;q=0, es":                       "es",
		"de;q=nan, *;q=0.1":                "en",
		"../../etc/passwd":                 "en",
		strings.Repeat("xx,", 4000) + "de": "en",
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Language", header)
		if got := Of(r); got != want {
			t.Errorf("%.40q: %s, want %s", header, got, want)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept-Language", "de")
	r.AddCookie(&http.Cookie{Name: CookieName, Value: "it"})
	if got := Of(r); got != "it" {
		t.Errorf("the chosen language is ignored: %s", got)
	}
}

func TestTextDoesNotExpandPlaceholdersInValues(t *testing.T) {
	if got := Text("de", "page.opensOn", "day", "{time}", "time", "8"); got != "Öffnet {time} um 8" {
		t.Error(got)
	}
	if got := Text("xx", "page.open"); got != "Open" {
		t.Error(got)
	}
}
