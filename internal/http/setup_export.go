package http

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"portlyn/internal/config"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

// ExportSetup writes what differs from the defaults. With a service only that.
func (s *Server) ExportSetup(ctx context.Context, service uint) ([]byte, error) {
	state, err := s.readSetup(ctx)
	if err != nil {
		return nil, err
	}
	file := &setup.File{Settings: map[string]any{}, Entries: map[string][]setup.Entry{}}
	if service == 0 {
		file.Settings = differing(state.settings, shippedSettings(), "")
	}
	for i := range setupKinds {
		kind := &setupKinds[i]
		items := state.items[kind.section]
		sort.SliceStable(items, func(a, b int) bool {
			left, right := items[a].name(kind), items[b].name(kind)
			return left < right || (left == right && setupAddress(kind.section, items[a].fields) < setupAddress(kind.section, items[b].fields))
		})
		for _, item := range items {
			if item.foreign && item.id == service && kind.section == setup.Services {
				return nil, errSetByLabels
			}
			if item.foreign || (service != 0 && (kind.section != setup.Services || item.id != service)) {
				continue
			}
			file.Entries[kind.section] = append(file.Entries[kind.section], kind.shorten(item))
		}
	}
	if service != 0 && len(file.Entries[setup.Services]) == 0 {
		return nil, store.ErrNotFound
	}
	return file.Encode(SetupFieldOrder)
}

func (k *setupKind) shorten(item setupItem) setup.Entry {
	defaults := map[string]any{}
	for name, value := range k.defaults {
		defaults[name] = value
	}
	if k.section == setup.Ports {
		defaults["target_port"] = item.fields["listen_port"]
	}
	name := item.name(k)
	entry := differing(item.fields, defaults, secretName(name))
	entry[k.key] = name
	if k.section == setup.Users {
		delete(entry, "password")
	}
	for _, field := range k.fields() {
		// What the API insists on is easier to understand when it is there.
		if field.name == "type" {
			entry[field.name] = item.fields[field.name]
		}
	}
	return entry
}

// differing keeps what is not a default and puts references for secrets.
func differing(fields, defaults map[string]any, prefix string) map[string]any {
	out := map[string]any{}
	for name, value := range fields {
		if _, secret := value.(storedSecret); secret {
			out[name] = map[string]any{"env": strings.TrimSuffix(strings.TrimPrefix(prefix+"_"+secretName(name), "_"), "_VALUE")}
			continue
		}
		inner, isMap := value.(map[string]any)
		if sameValue(value, defaults[name]) && !hasSecret(inner) {
			continue
		}
		if isMap {
			value = differing(inner, nil, prefix)
		} else if list, isList := value.([]any); isList {
			list = slices.Clone(list)
			for i := range list {
				if item, isMap := list[i].(map[string]any); isMap {
					list[i] = differing(item, nil, strings.TrimSuffix(prefix+"_"+secretName(textOf(item["name"])), "_"))
				}
			}
			value = list
		}
		out[name] = value
	}
	return out
}

func hasSecret(fields map[string]any) bool {
	for _, value := range fields {
		if _, secret := value.(storedSecret); secret {
			return true
		}
	}
	return false
}

var notInVariables = regexp.MustCompile(`[^A-Z0-9]+`)

func secretName(text string) string {
	name := strings.Trim(notInVariables.ReplaceAllString(strings.ToUpper(text), "_"), "_")
	if name != "" && name[0] >= '0' && name[0] <= '9' {
		name = "_" + name
	}
	return name
}

// shippedSettings are those of a hub without any configuration.
func shippedSettings() map[string]any {
	item := store.DefaultAppSettings(config.Config{
		OTP: config.OTPConfig{Enabled: true, TokenTTL: 10 * time.Minute, RequestLimit: 5, RequestWindow: 15 * time.Minute},
	})
	item.CrowdSecPollIntervalSecs = 60
	item.TunnelListenPort, item.TunnelCIDR, item.TunnelServerTunnelIP = 51820, "10.42.0.0/16", "10.42.0.1"
	return settingsFields(item)
}
