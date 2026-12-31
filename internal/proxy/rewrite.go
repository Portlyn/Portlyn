package proxy

import (
	"net/http"
	"net/url"
	"strings"
)

func cutPathPrefix(prefix, path string) (string, bool) {
	if prefix == "/" || !matchesPath(prefix, path) {
		return path, false
	}
	return stripRoutePrefix(prefix, path), true
}

// publicPath turns a path of the app into the one that visitors use. Browsers
// read a path with two slashes in front as another host.
func (d *delivery) publicPath(path string) string {
	path, _ = cutPathPrefix(d.basePath, path)
	path = "/" + strings.TrimLeft(path, "/")
	if d.routePath == "/" {
		return path
	}
	if path == "/" {
		return d.routePath + "/"
	}
	return d.routePath + path
}

// rewriteLocation keeps redirects of the app inside the public address. Apps
// build them from the address and path they are reached at themselves.
func (d *delivery) rewriteLocation(resp *http.Response, from visitor) {
	raw := resp.Header.Get("Location")
	location, err := url.Parse(raw)
	if raw == "" || err != nil || location.Opaque != "" {
		return
	}
	internal := location.Host != "" && (sameAuthority(location, resp.Request.Host) || sameAuthority(location, resp.Request.URL.Host))
	if location.Host != "" && !internal || !strings.HasPrefix(location.Path, "/") && !internal {
		return
	}
	path := location.EscapedPath()
	if path == "" {
		path = "/"
	}
	_, public := cutPathPrefix(d.routePath, path)
	if !internal && (d.basePath == "/" && d.routePath == "/" || public || d.ofOtherService(resp.Request, from.host, path)) {
		return
	}
	if !public {
		path = d.publicPath(path)
	}
	rewritten := (&url.URL{RawQuery: location.RawQuery, ForceQuery: location.ForceQuery, Fragment: location.Fragment, RawFragment: location.RawFragment}).String()
	rewritten = path + rewritten
	if rewritten != from.uri {
		resp.Header.Set("Location", rewritten)
	}
}

func sameAuthority(location *url.URL, host string) bool {
	port := func(authority *url.URL) string {
		if authority.Port() != "" {
			return authority.Port()
		}
		if location.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	other := &url.URL{Host: host}
	return strings.EqualFold(location.Hostname(), other.Hostname()) && port(location) == port(other)
}

// ofOtherService is true when another service has this path for itself.
func (d *delivery) ofOtherService(req *http.Request, host, path string) bool {
	route, found := d.manager.matchRoute(req.Context(), host, normalizePath(path))
	return found && route.Path != "/" && route.ServiceID != d.serviceID
}

func (d *delivery) rewriteCookiePaths(headers http.Header) {
	if d.basePath == "/" && d.routePath == "/" {
		return
	}
	lines := headers["Set-Cookie"]
	for i, line := range lines {
		parts := strings.Split(line, ";")
		for j := 1; j < len(parts); j++ {
			name, path, _ := strings.Cut(strings.TrimSpace(parts[j]), "=")
			if !strings.EqualFold(name, "path") || path == "/" || !strings.HasPrefix(path, "/") {
				continue
			}
			if _, public := cutPathPrefix(d.routePath, path); !public {
				parts[j] = " Path=" + d.publicPath(path)
			}
		}
		lines[i] = strings.Join(parts, ";")
	}
}
