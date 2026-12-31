// Package locale speaks to visitors in their own language. The admin area stays English.
package locale

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"portlyn/frontend/locales"
)

const (
	Fallback = "en"
	// CookieName holds the language somebody chose on the sign-in page.
	CookieName = "portlyn_language"
)

var texts = load()

func load() map[string]map[string]string {
	entries, err := locales.Files.ReadDir(".")
	if err != nil {
		panic(err)
	}
	loaded := make(map[string]map[string]string, len(entries))
	for _, entry := range entries {
		raw, err := locales.Files.ReadFile(entry.Name())
		if err != nil {
			panic(err)
		}
		var messages map[string]string
		if err := json.Unmarshal(raw, &messages); err != nil {
			panic(fmt.Errorf("%s: %w", entry.Name(), err))
		}
		loaded[strings.TrimSuffix(entry.Name(), ".json")] = messages
	}
	return loaded
}

// Known tells whether there are texts in this language.
func Known(language string) bool {
	_, ok := texts[language]
	return ok
}

// Text returns a text from frontend/locales. Values are pairs of a placeholder and its content.
func Text(language, key string, values ...string) string {
	text, ok := texts[language][key]
	if !ok {
		if text, ok = texts[Fallback][key]; !ok {
			return key
		}
	}
	pairs := make([]string, 0, len(values))
	for i := 0; i+1 < len(values); i += 2 {
		pairs = append(pairs, "{"+values[i]+"}", values[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Of returns the language of a visitor: the one they chose, or the first one of
// their browser that Portlyn speaks.
func Of(r *http.Request) string {
	if cookie, err := r.Cookie(CookieName); err == nil && Known(cookie.Value) {
		return cookie.Value
	}
	return accepted(r.Header.Get("Accept-Language"))
}

func accepted(header string) string {
	type wish struct {
		language string
		weight   float64
	}
	var wishes []wish
	for _, part := range strings.SplitN(header, ",", 21) {
		tag, parameter, _ := strings.Cut(part, ";")
		base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if !Known(base) {
			continue
		}
		weight := 1.0
		if value, ok := strings.CutPrefix(strings.TrimSpace(parameter), "q="); ok {
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil || !(parsed > 0) {
				continue
			}
			weight = parsed
		}
		wishes = append(wishes, wish{base, weight})
	}
	if len(wishes) == 0 {
		return Fallback
	}
	sort.SliceStable(wishes, func(a, b int) bool { return wishes[a].weight > wishes[b].weight })
	return wishes[0].language
}
