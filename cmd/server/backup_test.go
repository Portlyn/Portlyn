package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"portlyn/internal/config"
)

func TestReplaceInEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	before := "# keys\nJWT_SECRET=old\nexport CSRF_SECRET=old\nLOG_LEVEL=info\n#AUDIT_HMAC_SECRET=\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceInEnvFile(path, map[string]string{"JWT_SECRET": "a=b", "CSRF_SECRET": "c", "AUDIT_HMAC_SECRET": "d", "DATA_ENCRYPTION_LEGACY_SECRETS": ""}); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(path)
	if want := "# keys\nJWT_SECRET=a=b\nCSRF_SECRET=c\nLOG_LEVEL=info\n#AUDIT_HMAC_SECRET=\nAUDIT_HMAC_SECRET=d\n"; string(content) != want {
		t.Fatalf("%s", content)
	}
}

func TestBackupAndRestoreFromTheCommandLine(t *testing.T) {
	secrets := func(letter string) string {
		var lines strings.Builder
		for i, name := range generatedSecretKeys {
			lines.WriteString(name + "=" + strings.Repeat(letter, 40) + string(rune('a'+i)) + "\n")
		}
		return lines.String()
	}
	hub := func(letter string) string {
		dir := t.TempDir()
		content := "FRONTEND_BASE_URL=http://localhost\nHTTP_ADDR=127.0.0.1:1\nDATABASE_DRIVER=sqlite\nDATABASE_PATH=portlyn.db\n" + secrets(letter)
		if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	enter := func(dir string) {
		t.Chdir(dir)
		for _, name := range append([]string{"FRONTEND_BASE_URL", "HTTP_ADDR", "DATABASE_DRIVER", "DATABASE_PATH"}, generatedSecretKeys...) {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
	t.Setenv(passphraseVariable, "correct horse battery")
	file := filepath.Join(t.TempDir(), "hub.backup")

	enter(hub("x"))
	if err := runMigrateSubcommand(nil); err != nil {
		t.Fatal(err)
	}
	if err := runBackup([]string{file}); err != nil {
		t.Fatal(err)
	}
	other := hub("y")
	enter(other)
	if err := runRestore([]string{"--yes", file}); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(filepath.Join(other, ".env"))
	if !strings.Contains(string(content), secrets("x")) || strings.Contains(string(content), "yyyy") {
		t.Fatalf("the keys were not taken over:\n%s", content)
	}
}

func TestRestoreIntoAnEmptyVolume(t *testing.T) {
	clean := func(dir string) {
		t.Chdir(dir)
		for _, name := range generatedSecretKeys {
			t.Setenv(name, "")
		}
		t.Setenv("DATABASE_PATH", filepath.Join(dir, "data", "portlyn.db"))
		t.Setenv("HTTP_ADDR", "127.0.0.1:1")
	}
	t.Setenv(passphraseVariable, "correct horse battery")
	file := filepath.Join(t.TempDir(), "hub.backup")

	first := t.TempDir()
	clean(first)
	if _, err := config.LoadForStart(); err != nil {
		t.Fatal(err)
	}
	if err := runMigrateSubcommand(nil); err != nil {
		t.Fatal(err)
	}
	if err := runBackup([]string{file}); err != nil {
		t.Fatal(err)
	}
	second := t.TempDir()
	clean(second)
	if err := runRestore([]string{"--yes", file}); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(filepath.Join(first, "data", "keys.env"))
	got, _ := os.ReadFile(filepath.Join(second, "data", "keys.env"))
	if len(want) == 0 || string(want) != string(got) {
		t.Fatalf("other keys after the restore:\n%s\n%s", want, got)
	}
}
