// Package setup reads and writes the setup of a hub as a file.
package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	Settings          = "settings"
	Nodes             = "nodes"
	Networks          = "networks"
	Users             = "users"
	Groups            = "groups"
	SignInProviders   = "sign_in_providers"
	ClientAuthorities = "client_authorities"
	DNSProviders      = "dns_providers"
	Domains           = "domains"
	ServiceGroups     = "service_groups"
	Services          = "services"
	Ports             = "ports"
	Webhooks          = "webhooks"

	SchemaURL = "https://docs.portlyn.dev/setup.schema.json"
	MaxBytes  = 4 << 20
)

// Sections with entries, in the order in which they build on each other.
var Sections = []string{
	Nodes, Networks, Users, Groups, SignInProviders, ClientAuthorities, DNSProviders, Domains, ServiceGroups, Services, Ports, Webhooks,
}

type Entry = map[string]any

// File is a setup. A section that is missing differs from an empty one: only
// sections that are there are looked at when entries are removed.
type File struct {
	Settings map[string]any
	Entries  map[string][]Entry
}

func Parse(data []byte) (*File, error) {
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("larger than %d MB", MaxBytes>>20)
	}
	raw, err := decode(data)
	if err != nil {
		return nil, err
	}
	// Numbers and nested maps get the types they have in requests to the API.
	plain, err := json.Marshal(raw)
	if err != nil {
		return nil, errors.New("keys must be text")
	}
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(plain, &sections); err != nil {
		return nil, err
	}
	file := &File{Entries: map[string][]Entry{}}
	for name, section := range sections {
		if name == Settings {
			if err := json.Unmarshal(section, &file.Settings); err != nil {
				return nil, errors.New("settings must be names with values")
			}
			continue
		}
		if !slices.Contains(Sections, name) {
			return nil, fmt.Errorf("unknown section %q, there are %s, %s", name, Settings, strings.Join(Sections, ", "))
		}
		entries := []Entry{}
		if err := json.Unmarshal(section, &entries); err != nil {
			return nil, fmt.Errorf("%s must be a list of entries", name)
		}
		if slices.ContainsFunc(entries, func(entry Entry) bool { return len(entry) == 0 }) {
			return nil, fmt.Errorf("%s has an empty entry", name)
		}
		file.Entries[name] = entries
	}
	return file, nil
}

func decode(data []byte) (map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var raw map[string]any
	var wrongType *yaml.TypeError
	if err := decoder.Decode(&raw); errors.As(err, &wrongType) {
		return nil, fmt.Errorf("a setup consists of the sections %s, %s", Settings, strings.Join(Sections, ", "))
	} else if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	for {
		var more any
		if err := decoder.Decode(&more); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		if more != nil {
			return nil, errors.New("only one document is possible, remove the line --- between them")
		}
	}
	if left := MaxBytes; !fits(raw, &left) {
		return nil, fmt.Errorf("larger than %d MB with everything that its aliases repeat", MaxBytes>>20)
	}
	return raw, nil
}

// fits counts aliases as often as they are used, because they stay small in
// memory only until the setup is written out again.
func fits(value any, left *int) bool {
	*left--
	switch typed := value.(type) {
	case string:
		*left -= len(typed)
	case map[string]any:
		for key, child := range typed {
			if *left -= len(key); !fits(child, left) {
				return false
			}
		}
	case []any:
		for _, child := range typed {
			if !fits(child, left) {
				return false
			}
		}
	}
	return *left >= 0
}

// Load reads a file, or all YAML files of a folder as one setup.
func Load(path string) (*File, error) {
	paths, err := filesOf(path)
	if err != nil {
		return nil, err
	}
	out := &File{Entries: map[string][]Entry{}}
	for _, path := range paths {
		data, err := readLimited(path)
		if err != nil {
			return nil, err
		}
		file, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		file.anchorSecrets(filepath.Dir(path))
		for key, value := range file.Settings {
			if _, taken := out.Settings[key]; taken {
				return nil, fmt.Errorf("%s: %s is set in another file too", filepath.Base(path), key)
			}
			if out.Settings == nil {
				out.Settings = map[string]any{}
			}
			out.Settings[key] = value
		}
		for name, entries := range file.Entries {
			out.Entries[name] = append(out.Entries[name], entries...)
		}
	}
	return out, nil
}

func filesOf(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	items, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, item := range items {
		ext := strings.ToLower(filepath.Ext(item.Name()))
		if !strings.HasPrefix(item.Name(), ".") && (ext == ".yaml" || ext == ".yml") {
			paths = append(paths, filepath.Join(path, item.Name()))
		}
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("%s has no .yaml files", path)
	}
	return paths, nil
}

func readLimited(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxBytes {
		return nil, fmt.Errorf("%s is not a file of at most %d MB", path, MaxBytes>>20)
	}
	return os.ReadFile(path)
}

// Encode writes the setup with the fields of each entry in the given order.
func (f *File) Encode(order func(section string) []string) ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	add := func(to *yaml.Node, key string, value any) error {
		node, ok := value.(*yaml.Node)
		if !ok {
			node = &yaml.Node{}
			if err := node.Encode(value); err != nil {
				return err
			}
			flowSmall(node)
		}
		to.Content = append(to.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, node)
		return nil
	}
	if len(f.Settings) > 0 {
		if err := add(root, Settings, f.Settings); err != nil {
			return nil, err
		}
	}
	for _, name := range Sections {
		if len(f.Entries[name]) == 0 {
			continue
		}
		list := &yaml.Node{Kind: yaml.SequenceNode}
		for _, entry := range f.Entries[name] {
			item := &yaml.Node{Kind: yaml.MappingNode}
			for _, key := range order(name) {
				if value, ok := entry[key]; ok {
					if err := add(item, key, value); err != nil {
						return nil, err
					}
				}
			}
			list.Content = append(list.Content, item)
		}
		if err := add(root, name, list); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "# yaml-language-server: $schema=%s\n", SchemaURL)
	if len(root.Content) == 0 {
		return out.Bytes(), nil
	}
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(root); err != nil {
		return nil, err
	}
	return out.Bytes(), encoder.Close()
}

// MarshalJSON writes the same structure again, which is YAML as well.
func (f *File) MarshalJSON() ([]byte, error) {
	out := map[string]any{}
	if len(f.Settings) > 0 {
		out[Settings] = f.Settings
	}
	for name, entries := range f.Entries {
		out[name] = entries
	}
	return json.Marshal(out)
}

// flowSmall puts references to secrets on one line.
func flowSmall(node *yaml.Node) {
	if node.Kind == yaml.MappingNode && len(node.Content) == 2 && (node.Content[0].Value == "env" || node.Content[0].Value == "file") {
		node.Style = yaml.FlowStyle
		return
	}
	for _, child := range node.Content {
		flowSmall(child)
	}
}
