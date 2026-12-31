package config

import (
	"errors"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// ErrKeysFixed is returned when the keys come from the environment and the hub
// cannot replace them.
var ErrKeysFixed = errors.New("the keys of this hub are set as variables and differ from those of the backup")

// UseRestoredKeys replaces the keys that the hub made itself with those of a
// backup. The next load reads them. Undo puts the earlier ones back.
func UseRestoredKeys(restored map[string]string) (undo func() error, err error) {
	path := KeysPath()
	current, err := godotenv.Read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	names := append(KeyNames(), legacyKeys)
	keys := make(map[string]string, len(names))
	for _, name := range names {
		keys[name] = restored[name]
		if keys[name] == "" && name != legacyKeys {
			keys[name] = current[name]
		}
		if used := strings.TrimSpace(os.Getenv(name)); used != "" && used != current[name] && used != keys[name] {
			return nil, ErrKeysFixed
		}
	}
	if err := replaceKeys(path, current, keys); err != nil {
		return nil, err
	}
	return func() error {
		if current == nil {
			return errors.Join(os.Remove(path), unsetKeys(keys))
		}
		return replaceKeys(path, keys, current)
	}, nil
}

func replaceKeys(path string, from, to map[string]string) error {
	if err := WriteKeys(path, to); err != nil {
		return err
	}
	return unsetKeys(from)
}

// unsetKeys takes keys of the file out of the environment again, where they
// would win over the file.
func unsetKeys(keys map[string]string) error {
	for name, value := range keys {
		if strings.TrimSpace(os.Getenv(name)) != value {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			return err
		}
	}
	return nil
}
