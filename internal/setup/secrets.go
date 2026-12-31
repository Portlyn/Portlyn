package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Reference tells where a secret is: {env: NAME} or {file: path}.
func Reference(value any) (kind, name string, ok bool) {
	fields, isMap := value.(map[string]any)
	if !isMap || len(fields) != 1 {
		return "", "", false
	}
	for _, kind := range []string{"env", "file"} {
		if name, ok := fields[kind].(string); ok && strings.TrimSpace(name) != "" {
			return kind, strings.TrimSpace(name), true
		}
	}
	return "", "", false
}

// Resolve puts in the secrets behind references. Those that are not there
// stay as references. Only call it for files of the machine itself.
func (f *File) Resolve() error {
	var problems []error
	f.eachValue(func(value any) any {
		kind, name, ok := Reference(value)
		if !ok {
			return value
		}
		if kind == "env" {
			if secret, found := os.LookupEnv(name); found && secret != "" {
				return secret
			}
			return value
		}
		data, err := readLimited(name)
		if errors.Is(err, os.ErrNotExist) {
			return value
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("secret file: %w", err))
			return value
		}
		return strings.TrimRight(string(data), "\r\n")
	})
	return errors.Join(problems...)
}

func (f *File) anchorSecrets(dir string) {
	f.eachValue(func(value any) any {
		if kind, name, ok := Reference(value); ok && kind == "file" && !filepath.IsAbs(name) {
			return map[string]any{"file": filepath.Join(dir, name)}
		}
		return value
	})
}

func (f *File) eachValue(change func(any) any) {
	for key, value := range f.Settings {
		f.Settings[key] = walk(value, change)
	}
	for _, entries := range f.Entries {
		for _, entry := range entries {
			for key, value := range entry {
				entry[key] = walk(value, change)
			}
		}
	}
}

func walk(value any, change func(any) any) any {
	if _, _, ok := Reference(value); ok {
		return change(value)
	}
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = walk(child, change)
		}
	case []any:
		for i, child := range typed {
			typed[i] = walk(child, change)
		}
	}
	return value
}
