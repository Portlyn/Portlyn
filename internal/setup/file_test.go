package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadFolderWithSecretsNextToIt(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"a.yaml":    "settings: {smtp_password: {file: mail}}\ndomains: [{name: a.example}]\n",
		"b.yml":     "domains: [{name: b.example, notes: {env: SETUP_NOT_SET}}]\n",
		"notes.txt": "not yaml: [",
		"mail":      "geheim\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Resolve(); err != nil {
		t.Fatal(err)
	}
	if file.Settings["smtp_password"] != "geheim" || len(file.Entries[Domains]) != 2 {
		t.Fatalf("got %+v", file)
	}
	if kind, name, ok := Reference(file.Entries[Domains][1]["notes"]); !ok || kind != "env" || name != "SETUP_NOT_SET" {
		t.Fatal("a missing secret must stay a reference")
	}
}

func TestParseRefusesWhatItDoesNotKnow(t *testing.T) {
	for text, want := range map[string]string{
		"service: []":          "unknown section",
		"services: {a: 1}":     "must be a list",
		"services: [null]":     "empty entry",
		"services: [{name: a}": "yaml",
	} {
		if _, err := Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
