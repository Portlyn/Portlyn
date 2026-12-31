package main

import (
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

var inlineScriptPattern = regexp.MustCompile(`(?is)<script(?:\s[^>]*)?>(.*?)</script>`)
var scriptSrcPattern = regexp.MustCompile(`(?is)^<script[^>]*\ssrc\s*=`)

// embeddedScriptHashes gives the hashes of the inline scripts of a page, so the
// CSP can list them instead of allowing 'unsafe-inline'. It names only those of
// the page: all together are too long for the header buffer of nginx.
func embeddedScriptHashes() func(address string) []string {
	sub, err := fs.Sub(embeddedFrontend, "frontend_dist")
	if err != nil {
		return nil
	}
	return scriptHashesOf(sub)
}

func scriptHashesOf(sub fs.FS) func(address string) []string {
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	pages := make(map[string][]string)
	_ = fs.WalkDir(sub, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".html") {
			return nil
		}
		content, readErr := fs.ReadFile(sub, name)
		if readErr != nil {
			return nil
		}
		var hashes []string
		for _, match := range inlineScriptPattern.FindAllSubmatch(content, -1) {
			if scriptSrcPattern.Match(match[0]) || len(match[1]) == 0 {
				continue
			}
			sum := sha256.Sum256(match[1])
			hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		}
		slices.Sort(hashes)
		pages[name] = slices.Compact(hashes)
		return nil
	})
	return func(address string) []string { return pages[embeddedFileFor(sub, address)] }
}
