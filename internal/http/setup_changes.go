package http

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"portlyn/internal/setup"
)

const (
	setupCreate = "create"
	setupChange = "change"
	setupDelete = "delete"
)

type SetupChange struct {
	Action  string             `json:"action"`
	Section string             `json:"section"`
	Kind    string             `json:"kind"`
	Name    string             `json:"name"`
	ID      uint               `json:"id,omitempty"`
	Fields  []SetupFieldChange `json:"fields,omitempty"`
}

type SetupFieldChange struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Secret values are never shown.
	Secret bool `json:"secret,omitempty"`
}

// Words says the change in one line for the entry and one for each field.
func (c SetupChange) Words() string {
	verb := map[string]string{setupCreate: "create", setupChange: "change", setupDelete: "delete"}[c.Action]
	var out strings.Builder
	if c.Section != setup.Settings {
		fmt.Fprintf(&out, "%s %s %s\n", verb, c.Kind, c.Name)
	} else {
		out.WriteString("change settings\n")
	}
	for _, field := range c.Fields {
		switch {
		case field.Secret:
			fmt.Fprintf(&out, "  %s: new secret\n", field.Name)
		case field.From == "":
			fmt.Fprintf(&out, "  %s: %s\n", field.Name, field.To)
		case field.To == "":
			fmt.Fprintf(&out, "  %s: no longer %s\n", field.Name, field.From)
		default:
			fmt.Fprintf(&out, "  %s: %s instead of %s\n", field.Name, field.To, field.From)
		}
	}
	return out.String()
}

const secretText = "a secret"

func (r *setupRun) changes() []SetupChange {
	out := []SetupChange{}
	for _, field := range compareFields(r.before.settings, r.after.settings, r.secrets[setup.Settings]) {
		out = append(out, SetupChange{Action: setupChange, Section: setup.Settings, Kind: "setting", Name: field.Name, Fields: []SetupFieldChange{field}})
	}
	for i := range setupKinds {
		kind := &setupKinds[i]
		before := map[uint]setupItem{}
		for _, item := range r.before.items[kind.section] {
			before[item.id] = item
		}
		var changes []SetupChange
		add := func(action string, item setupItem, fields []SetupFieldChange) {
			changes = append(changes, SetupChange{Action: action, Section: kind.section, Kind: kind.word, Name: item.name(kind), ID: item.id, Fields: fields})
		}
		for _, item := range r.after.items[kind.section] {
			old, existed := before[item.id]
			delete(before, item.id)
			if !existed {
				fields := compareFields(kind.defaults, item.fields, nil)
				fields = slices.DeleteFunc(fields, func(field SetupFieldChange) bool { return field.Name == kind.key })
				for i := range fields {
					if fields[i].To != "" {
						fields[i].From = ""
					}
				}
				add(setupCreate, item, fields)
			} else if fields := compareFields(old.fields, item.fields, r.secrets[setupEntryKey(kind.section, item.id)]); len(fields) > 0 {
				add(setupChange, item, fields)
			}
		}
		for _, item := range before {
			add(setupDelete, item, nil)
		}
		sort.SliceStable(changes, func(a, b int) bool { return changes[a].Name < changes[b].Name })
		out = append(out, changes...)
	}
	return out
}

func compareFields(before, after map[string]any, secrets []string) []SetupFieldChange {
	old, now := map[string]string{}, map[string]string{}
	flatten(before, "", old)
	flatten(after, "", now)
	names := slices.Clone(secrets)
	for name := range old {
		names = append(names, name)
	}
	for name := range now {
		names = append(names, name)
	}
	slices.Sort(names)
	var out []SetupFieldChange
	nothing := func(text string) bool { return text == "" || text == "off" || text == "0" }
	for _, name := range slices.Compact(names) {
		switch {
		case !slices.Contains(secrets, name) && nothing(old[name]) && nothing(now[name]):
		case slices.Contains(secrets, name) || (old[name] != now[name] && now[name] == secretText):
			out = append(out, SetupFieldChange{Name: name, Secret: true})
		case old[name] != now[name]:
			out = append(out, SetupFieldChange{Name: name, From: shortText(old[name]), To: shortText(now[name])})
		}
	}
	return out
}

// shortText fits a value into the line that people read.
func shortText(text string) string {
	if strings.HasPrefix(text, "-----BEGIN ") {
		return "a certificate"
	}
	return strings.ReplaceAll(text, "\n", " ")
}

func flatten(fields map[string]any, path string, out map[string]string) {
	for key, value := range fields {
		if inner, ok := value.(map[string]any); ok {
			flatten(inner, path+key+".", out)
		} else if text := valueText(value); text != "" {
			out[path+key] = text
		}
	}
}

func valueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case storedSecret:
		return secretText
	case string:
		return typed
	case bool:
		if typed {
			return "on"
		}
		return "off"
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(typed))
		separator := ", "
		for _, item := range typed {
			if _, isMap := item.(map[string]any); isMap {
				separator = "; "
			}
			parts = append(parts, valueText(item))
		}
		return strings.Join(parts, separator)
	case map[string]any:
		var parts []string
		for _, name := range slices.Sorted(maps.Keys(typed)) {
			if !isEmptyValue(typed[name]) {
				parts = append(parts, name+" "+valueText(typed[name]))
			}
		}
		return strings.Join(parts, ", ")
	}
	data, _ := json.Marshal(value)
	return string(data)
}
