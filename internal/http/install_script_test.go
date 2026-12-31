package http

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scriptBox runs the install script in a folder that stands in for the whole
// machine, with programs that only write down how they were called.
type scriptBox struct {
	t    *testing.T
	root string
	os   string
}

func newScriptBox(t *testing.T, system string) *scriptBox {
	t.Helper()
	box := &scriptBox{t: t, root: t.TempDir(), os: system}
	for _, dir := range []string{"bin", "usr", "etc", "units", "daemons", "lib", "log"} {
		if err := os.Mkdir(filepath.Join(box.root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	note := func(name string) string { return `echo "` + name + ` $*" >> "` + box.path("calls") + `"` }
	box.program("uname", `[ "$1" = "-s" ] && echo `+system+` || echo x86_64`)
	box.program("id", "echo 0")
	box.program("chown", note("chown"))
	box.program("cosign", "exit 0")
	box.program("curl", `case "$4" in
  *checksums.txt) printf 'agent' | sha256sum | sed "s/-$/portlyn-nodeagent-`+strings.ToLower(system)+`-amd64/" > "$3" ;;
  *portlyn-nodeagent-*) printf 'agent' > "$3" ;;
  *) : > "$3" ;;
esac`)
	if system == "Darwin" {
		box.program("launchctl", note("launchctl"))
	} else {
		box.program("systemctl", note("systemctl"))
	}
	return box
}

func (b *scriptBox) path(parts ...string) string {
	return filepath.Join(append([]string{b.root}, parts...)...)
}

func (b *scriptBox) program(name, body string) {
	b.t.Helper()
	if err := os.WriteFile(b.path("bin", name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		b.t.Fatal(err)
	}
}

func (b *scriptBox) run(args ...string) string {
	b.t.Helper()
	script := installNodeScript
	for old, now := range map[string]string{
		`PATH="${PATH}:/usr/local/bin:/usr/bin:/bin"`:            `PATH="` + b.path("bin") + `:/usr/bin:/bin"`,
		`INSTALL_DIR="/usr/local/bin"`:                           `INSTALL_DIR="` + b.path("usr") + `"`,
		`STATE_DIR="/var/lib/portlyn-nodeagent"`:                 `STATE_DIR="` + b.path("lib", "agent") + `"`,
		`PRIVATE_STATE_DIR="/var/lib/private/portlyn-nodeagent"`: `PRIVATE_STATE_DIR="` + b.path("lib", "private") + `"`,
		`CONFIG_DIR="/etc/portlyn-nodeagent"`:                    `CONFIG_DIR="` + b.path("etc", "agent") + `"`,
		`UNIT_DIR="/etc/systemd/system"`:                         `UNIT_DIR="` + b.path("units") + `"`,
		`PLIST_DIR="/Library/LaunchDaemons"`:                     `PLIST_DIR="` + b.path("daemons") + `"`,
		`MAC_LOG="/var/log/portlyn-nodeagent.log"`:               `MAC_LOG="` + b.path("log", "agent.log") + `"`,
	} {
		if strings.Count(script, "\n"+old+"\n") != 1 {
			b.t.Fatalf("the script no longer has the line %s", old)
		}
		script = strings.Replace(script, "\n"+old+"\n", "\n"+now+"\n", 1)
	}
	script = strings.NewReplacer("__API_BASE__", "https://hub.example.com", "__DOWNLOAD_BASE__", "https://downloads.invalid", "__VERSION__", "latest").Replace(script)
	cmd := exec.Command("/bin/sh", append([]string{"-s", "--"}, args...)...)
	cmd.Stdin = strings.NewReader(script)
	cmd.Dir = b.root
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.t.Fatalf("install script: %v\n%s", err, out)
	}
	return string(out)
}

func (b *scriptBox) read(parts ...string) string {
	b.t.Helper()
	raw, err := os.ReadFile(b.path(parts...))
	if err != nil {
		b.t.Fatal(err)
	}
	return string(raw)
}

func (b *scriptBox) left() (files []string) {
	for _, dir := range []string{"usr", "etc", "units", "daemons", "lib", "log"} {
		_ = filepath.WalkDir(b.path(dir), func(path string, entry os.DirEntry, _ error) error {
			if !entry.IsDir() {
				files = append(files, path)
			}
			return nil
		})
	}
	return files
}

func TestInstallScriptOnLinux(t *testing.T) {
	box := newScriptBox(t, "Linux")
	box.run("--token", "FIRST", "--name", `100% "home" $PATH`)
	box.run("--token", "SECOND", "--name", `100% "home" $PATH`)
	if got := box.read("etc", "agent", "enrollment-token"); got != "SECOND" {
		t.Fatalf("token %q", got)
	}
	info, err := os.Stat(box.path("etc", "agent", "enrollment-token"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("token file %v, %v", info.Mode(), err)
	}
	unit := box.read("units", "portlyn-nodeagent.service")
	if !strings.Contains(unit, `--api "https://hub.example.com" --name "100%% \"home\" $$PATH" --state`) {
		t.Fatalf("values are not quoted for systemd:\n%s", unit)
	}
	if strings.Contains(unit, "SECOND") {
		t.Fatal("the token is in the unit file")
	}
	if got := strings.Count(box.read("calls"), "systemctl restart portlyn-nodeagent.service"); got != 2 {
		t.Fatalf("%d restarts for two installations", got)
	}
	box.run("--uninstall")
	if left := box.left(); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
	if !strings.Contains(box.read("calls"), "systemctl disable --now portlyn-nodeagent.service") {
		t.Fatal("the service was not stopped")
	}
}

func TestInstallScriptOnMacOS(t *testing.T) {
	box := newScriptBox(t, "Darwin")
	box.run("--token", "FIRST", "--name", "Tom & <Jerry>")
	plist := box.read("daemons", "dev.portlyn.nodeagent.plist")
	var values []string
	for decoder := xml.NewDecoder(bytes.NewBufferString(plist)); ; {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("plist: %v\n%s", err, plist)
		}
		if text, ok := token.(xml.CharData); ok && strings.TrimSpace(string(text)) != "" {
			values = append(values, string(text))
		}
	}
	want := fmt.Sprintf("--name Tom & <Jerry> --state %s --token-file %s", box.path("lib", "agent", "state.json"), box.path("lib", "agent", "enrollment-token"))
	if got := strings.Join(values, " "); !strings.Contains(got, want) {
		t.Fatalf("plist has %s", got)
	}
	if calls := box.read("calls"); !strings.Contains(calls, "launchctl bootstrap system "+box.path("daemons", "dev.portlyn.nodeagent.plist")) {
		t.Fatalf("not started:\n%s", calls)
	}
	box.run("--uninstall")
	if left := box.left(); len(left) > 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestInstallScriptsNameTheHub(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	for _, path := range []string{"/install.sh", "/install.ps1"} {
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, "http://localhost:3000") || strings.Contains(body, "__") {
			t.Errorf("%s: %d\n%s", path, rec.Code, body)
		}
	}
}
