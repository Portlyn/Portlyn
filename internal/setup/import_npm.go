package setup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "github.com/glebarez/go-sqlite" // reads the database
)

type npmHost struct {
	id, port, access    int
	names, scheme, host string
	advanced, locations string
	enabled             bool

	accessName            string
	satisfyAny, hasLogins bool
	allowed, denied       []string
}

type npmLocation struct {
	Path     string `json:"path"`
	Scheme   string `json:"forward_scheme"`
	Host     string `json:"forward_host"`
	Port     any    `json:"forward_port"`
	Advanced string `json:"advanced_config"`
}

// FromNginxProxyManager reads the database.sqlite of Nginx Proxy Manager.
func FromNginxProxyManager(ctx context.Context, path string) (*Import, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=ro"}).String())
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	hosts, err := npmHosts(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("this is no database of Nginx Proxy Manager: %w", err)
	}
	out := newImport()
	for _, host := range hosts {
		if err := npmAccess(ctx, db, &host); err != nil {
			return nil, err
		}
		out.npmService(host)
	}
	if err := out.npmStreams(ctx, db); err != nil {
		return nil, err
	}
	if err := out.npmRedirects(ctx, db); err != nil {
		return nil, err
	}
	dead, err := npmStrings(ctx, db, "SELECT domain_names FROM dead_host WHERE is_deleted = 0 ORDER BY id")
	if err != nil {
		return nil, err
	}
	for _, names := range dead {
		out.leaveOut(strings.Join(npmNames(names), ", "), "404 host")
	}
	return out, nil
}

func npmHosts(ctx context.Context, db *sql.DB) ([]npmHost, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, domain_names, forward_scheme, forward_host, forward_port, access_list_id,
		COALESCE(advanced_config, ''), COALESCE(locations, ''), enabled FROM proxy_host WHERE is_deleted = 0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []npmHost
	for rows.Next() {
		var item npmHost
		if err := rows.Scan(&item.id, &item.names, &item.scheme, &item.host, &item.port, &item.access, &item.advanced, &item.locations, &item.enabled); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func npmAccess(ctx context.Context, db *sql.DB, host *npmHost) error {
	if host.access == 0 {
		return nil
	}
	err := db.QueryRowContext(ctx, "SELECT name, satisfy_any FROM access_list WHERE id = ?", host.access).Scan(&host.accessName, &host.satisfyAny)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if host.allowed, err = npmStrings(ctx, db, "SELECT address FROM access_list_client WHERE directive = 'allow' AND access_list_id = ? ORDER BY id", host.access); err != nil {
		return err
	}
	if host.denied, err = npmStrings(ctx, db, "SELECT address FROM access_list_client WHERE directive = 'deny' AND access_list_id = ? ORDER BY id", host.access); err != nil {
		return err
	}
	logins, err := npmStrings(ctx, db, "SELECT username FROM access_list_auth WHERE access_list_id = ?", host.access)
	host.hasLogins = len(logins) > 0
	return err
}

func (i *Import) npmService(host npmHost) {
	names := npmNames(host.names)
	if len(names) == 0 {
		return
	}
	var locations []npmLocation
	_ = json.Unmarshal([]byte(host.locations), &locations)
	for _, name := range names {
		i.npmEntry(host, name, "/", host.scheme, host.host, host.port)
		for _, location := range locations {
			path := "/" + strings.Trim(location.Path, "/")
			if location.Host == "" || strings.ContainsAny(location.Path, "~ ^$*") || strings.Contains(location.Host, "/") {
				i.leaveOut(name, "location %s", location.Path)
				continue
			}
			i.npmEntry(host, name, path, location.Scheme, location.Host, location.Port)
			if strings.TrimSpace(location.Advanced) != "" {
				i.leaveOut(name, "own Nginx settings of location %s", location.Path)
			}
		}
	}
	if strings.TrimSpace(host.advanced) != "" {
		i.leaveOut(names[0], "own Nginx settings")
	}
	if host.hasLogins {
		i.leaveOut(names[0], "the logins of access list %s, it asks for an account instead", host.accessName)
	}
}

func (i *Import) npmEntry(host npmHost, name, path, scheme, to string, port any) {
	entry := Entry{"name": name, "target_url": target(scheme, to, port), "pass_host_header": true, "access_policy": policy("public")}
	if path != "/" {
		entry["name"], entry["path"], entry["delivery"] = name+" "+path, path, map[string]any{"keep_path": true}
	}
	if !i.address(entry, name) {
		i.leaveOut(name, "it has no domain")
		return
	}
	if scheme == "https" {
		// Nginx Proxy Manager never checks these certificates.
		entry["upstream_skip_verify"] = true
	}
	if !host.enabled {
		entry["enabled"] = false
	}
	if host.access != 0 {
		i.npmLimits(entry, host, name)
	}
	i.add(Services, entry)
}

func (i *Import) npmLimits(entry Entry, host npmHost, name string) {
	open := slices.Contains(host.allowed, "all")
	limited := len(host.allowed) > 0 && !open
	if limited {
		entry["ip_allowlist"] = i.npmNetwork(host)
	}
	for _, address := range host.denied {
		if address == "all" {
			continue
		}
		blocked, _ := entry["ip_blocklist"].([]any)
		entry["ip_blocklist"] = append(blocked, address)
	}
	if !limited || host.hasLogins {
		entry["access_policy"] = policy("authenticated")
	}
	if host.satisfyAny && host.hasLogins && limited {
		delete(entry, "ip_allowlist")
		entry["access_rules"] = []any{map[string]any{"name": host.accessName, "action": "allow", "sources": i.npmNetwork(host)}}
	}
	if !limited && !host.hasLogins {
		i.leaveOut(name, "access list %s, it asks for an account instead", host.accessName)
	}
}

// npmNetwork names the addresses of an access list, so that they are in one
// place again.
func (i *Import) npmNetwork(host npmHost) []any {
	name, addresses := strings.TrimSpace(host.accessName), anyList(host.allowed)
	if strings.Trim(name, "0123456789") == "" {
		return addresses
	}
	for _, entry := range i.File.Entries[Networks] {
		if !strings.EqualFold(entry["name"].(string), name) {
			continue
		}
		if !slices.Equal(entry["addresses"].([]any), addresses) {
			return addresses
		}
		return []any{"network:" + entry["name"].(string)}
	}
	i.add(Networks, Entry{"name": name, "addresses": addresses})
	return []any{"network:" + name}
}

func (i *Import) npmRedirects(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT domain_names, forward_scheme, forward_domain_name, forward_http_code, preserve_path,
		COALESCE(advanced_config, ''), enabled FROM redirection_host WHERE is_deleted = 0 ORDER BY id`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var names, scheme, to, advanced string
		var code int
		var keepPath, enabled bool
		if err := rows.Scan(&names, &scheme, &to, &code, &keepPath, &advanced, &enabled); err != nil {
			return err
		}
		if scheme != "http" {
			// The others are https and the one of the visitor.
			scheme = "https"
		}
		for _, name := range npmNames(names) {
			redirect := map[string]any{"on": true}
			if keepPath {
				redirect["keep_path"] = true
			}
			if code == 301 || code == 308 {
				redirect["permanent"] = true
			}
			entry := Entry{"name": name, "target_url": scheme + "://" + to, "access_policy": policy("public"), "delivery": map[string]any{"redirect": redirect}}
			if !enabled {
				entry["enabled"] = false
			}
			if !i.address(entry, name) {
				i.leaveOut(name, "it has no domain")
				continue
			}
			i.add(Services, entry)
			if strings.TrimSpace(advanced) != "" {
				i.leaveOut(name, "own Nginx settings")
			}
		}
	}
	return rows.Err()
}

func (i *Import) npmStreams(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT incoming_port, forwarding_host, forwarding_port, tcp_forwarding, udp_forwarding, enabled
		FROM stream WHERE is_deleted = 0 ORDER BY incoming_port`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var from, to int
		var host string
		var tcp, udp, enabled bool
		if err := rows.Scan(&from, &host, &to, &tcp, &udp, &enabled); err != nil {
			return err
		}
		protocol := "tcp"
		if udp {
			protocol = "udp"
			if tcp {
				protocol = "tcp+udp"
			}
		}
		entry := Entry{"name": fmt.Sprintf("Port %d", from), "protocol": protocol, "listen_port": from, "target_host": host}
		if to != from {
			entry["target_port"] = to
		}
		if !enabled {
			entry["enabled"] = false
		}
		i.add(Ports, entry)
	}
	return rows.Err()
}

func npmNames(raw string) []string {
	var names []string
	_ = json.Unmarshal([]byte(raw), &names)
	return names
}

func npmStrings(ctx context.Context, db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}
