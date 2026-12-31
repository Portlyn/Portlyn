//go:build !windows

package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeSystemctl answers with one line of states per call and repeats the last.
func fakeSystemctl(t *testing.T, states string) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
[ "$1" = show ] || exit 0
n=$(cat "` + dir + `/n" 2>/dev/null || echo 0)
n=$((n + 1))
echo $n > "` + dir + `/n"
line=$(sed -n "${n}p" "` + dir + `/states")
[ -n "$line" ] || line=$(tail -n 1 "` + dir + `/states")
for item in $line; do echo "$item"; done
`
	for name, content := range map[string]string{"systemctl": script, "states": states} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func TestRestartWatchesTheNewVersion(t *testing.T) {
	running := "ActiveState=active SubState=running NRestarts=0\n"
	for name, test := range map[string]struct {
		states  string
		healthy func(context.Context) error
		fails   bool
	}{
		"runs":           {states: running},
		"slow start":     {states: "ActiveState=activating SubState=start NRestarts=0\n" + running},
		"crashes":        {states: running + "ActiveState=activating SubState=auto-restart NRestarts=0\n" + "ActiveState=active SubState=running NRestarts=1\n", fails: true},
		"gives up":       {states: "ActiveState=failed SubState=failed NRestarts=0\n", fails: true},
		"never answers":  {states: running, healthy: func(context.Context) error { return errors.New("refused") }, fails: true},
		"answers itself": {states: running, healthy: func(context.Context) error { return nil }},
	} {
		t.Run(name, func(t *testing.T) {
			fakeSystemctl(t, test.states)
			service := Service{Unit: "portlyn.service", Healthy: test.healthy, poll: 5 * time.Millisecond, settle: 100 * time.Millisecond, limit: 2 * time.Second}
			if err := service.Restart(context.Background()); errors.Is(err, ErrDidNotStart) != test.fails || (err != nil) != test.fails {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestEnvironmentFiles(t *testing.T) {
	fakeSystemctl(t, "EnvironmentFiles=/etc/portlyn.env WorkingDirectory=/var/lib/portlyn\n")
	if files := (Service{Unit: "x"}).EnvironmentFiles(context.Background()); !slices.Equal(files, []string{"/etc/portlyn.env", "/var/lib/portlyn/.env"}) {
		t.Fatal(files)
	}
}

func TestPutBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portlyn")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup, err := AtomicSwap(path, strings.NewReader("new"), 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if err := PutBack(path, backup, 0o755); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if string(content) != "old" || info.Mode().Perm() != 0o755 {
		t.Fatalf("%q %v", content, info.Mode())
	}
}
