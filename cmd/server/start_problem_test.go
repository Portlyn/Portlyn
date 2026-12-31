package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"portlyn/internal/config"
)

func TestUnusableFolderIsNamedAtTheFirstStart(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"JWT_SECRET", "DATABASE_URL", "ALLOW_INSECURE_DEV_MODE"} {
		t.Setenv(name, "")
	}
	if err := os.WriteFile("file", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_PATH", filepath.Join("file", "portlyn.db"))
	cfg, err := config.LoadForStart()
	if err == nil {
		t.Fatal("expected the keys to fail")
	}
	var out strings.Builder
	printStartProblem(&out, cfg, err)
	if !strings.Contains(out.String(), err.Error()) || strings.Contains(out.String(), "configuration error") {
		t.Fatalf("unexpected output: %s", out.String())
	}
}
