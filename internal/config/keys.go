package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

// keysFile holds the keys of a hub that was started without any.
const keysFile = "keys.env"

const legacyKeys = "DATA_ENCRYPTION_LEGACY_SECRETS"

var keyNames = []string{
	"JWT_SECRET",
	"JWT_SIGNING_SECRET",
	"SESSION_BRIDGE_SECRET",
	"OIDC_STATE_SECRET",
	"MFA_ENCRYPTION_SECRET",
	"CSRF_SECRET",
	"DATA_ENCRYPTION_SECRET",
	"AUDIT_HMAC_SECRET",
}

// KeyNames lists the variables with keys that stored data depends on.
func KeyNames() []string {
	return append([]string(nil), keyNames...)
}

func dataDir() string {
	if os.Getenv("DATABASE_URL") != "" && !strings.EqualFold(os.Getenv("DATABASE_DRIVER"), "sqlite") {
		return filepath.Dir(getEnv("CERTIFICATE_STORAGE_DIR", "certificates"))
	}
	return filepath.Dir(getEnv("DATABASE_PATH", "portlyn.db"))
}

// KeysPath is where a hub keeps the keys it made itself.
func KeysPath() string {
	return filepath.Join(dataDir(), keysFile)
}

// useKeysFile fills in the keys the hub made itself. With create it makes them
// when there are none and no data that needs others.
func useKeysFile(create bool) (made bool, err error) {
	path := KeysPath()
	stored, err := godotenv.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		if !create || anyKeySet() || hasDatabase() {
			return false, nil
		}
		return true, createKeys(path)
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	return false, setMissing(stored)
}

func anyKeySet() bool {
	for _, name := range keyNames {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return true
		}
	}
	return false
}

func hasDatabase() bool {
	if os.Getenv("DATABASE_URL") != "" {
		return false
	}
	info, err := os.Stat(getEnv("DATABASE_PATH", "portlyn.db"))
	return err == nil && info.Size() > 0
}

func createKeys(path string) error {
	keys := make(map[string]string, len(keyNames))
	for _, name := range keyNames {
		keys[name] = randomSecret(48)
	}
	if err := WriteKeys(path, keys); err != nil {
		return err
	}
	return setMissing(keys)
}

// WriteKeys stores keys so that only the hub can read them.
func WriteKeys(path string, keys map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	var content strings.Builder
	for _, name := range append(KeyNames(), legacyKeys) {
		if value := keys[name]; value != "" {
			content.WriteString(name + "=" + value + "\n")
		}
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+keysFile+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString(content.String()); err != nil {
		_ = file.Close()
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func setMissing(keys map[string]string) error {
	for name, value := range keys {
		if strings.TrimSpace(os.Getenv(name)) == "" {
			if err := os.Setenv(name, value); err != nil {
				return err
			}
		}
	}
	return nil
}
