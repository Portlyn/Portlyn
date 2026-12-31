package main

import (
	"slices"
	"testing"
	"testing/fstest"
)

func TestPagesListOnlyTheirOwnScripts(t *testing.T) {
	page := func(script string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(`<script src="/a.js"></script><script>` + script + `</script><script>same()</script>`)}
	}
	sub := fstest.MapFS{"index.html": page("home()"), "login/index.html": page("login()"), "a.js": {Data: []byte("a()")}}
	hashes := scriptHashesOf(sub)
	home, login := hashes("/"), hashes("/login/")
	if len(home) != 2 || len(login) != 2 || slices.Equal(home, login) {
		t.Fatalf("home %v, login %v", home, login)
	}
	if !slices.Equal(hashes("/login"), login) || !slices.Equal(hashes("/unknown"), home) || len(hashes("/a.js")) != 0 {
		t.Fatal("the hashes do not belong to the page that is served")
	}
	if scriptHashesOf(fstest.MapFS{}) != nil {
		t.Fatal("without pages there are no hashes")
	}
}
