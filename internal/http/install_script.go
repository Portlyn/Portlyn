package http

import (
	_ "embed"
	stdhttp "net/http"
	"os"
	"strings"
)

//go:embed assets/install-node.sh
var installNodeScript string

//go:embed assets/install-node.ps1
var installNodePowerShell string

const defaultNodeAgentDownloadBase = "https://github.com/portlyn/portlyn/releases"

func (s *Server) nodeAgentDownloadBase() string {
	if v := strings.TrimSpace(os.Getenv("PORTLYN_NODEAGENT_DOWNLOAD_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultNodeAgentDownloadBase
}

func (s *Server) handleInstallScript(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	s.writeInstallScript(w, "text/x-shellscript; charset=utf-8", installNodeScript)
}

func (s *Server) handleInstallPowerShell(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	s.writeInstallScript(w, "text/plain; charset=utf-8", installNodePowerShell)
}

func (s *Server) writeInstallScript(w stdhttp.ResponseWriter, contentType, script string) {
	script = strings.NewReplacer(
		"__API_BASE__", s.nodeAgentAPIBaseHint(),
		"__DOWNLOAD_BASE__", s.nodeAgentDownloadBase(),
		"__VERSION__", "latest",
	).Replace(script)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(script))
}
