// Package backup writes everything a hub knows into one encrypted file and
// brings it back, also on another kind of database.
package backup

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"gorm.io/gorm"

	"portlyn/internal/store"
)

const (
	formatVersion = 1
	// MinPassphrase is short on purpose: the key derivation is slow.
	MinPassphrase = 8
	// maxLine limits a single record, so that a broken file cannot fill the memory.
	maxLine = 64 << 20
)

// workFactor makes guessing a passphrase take about a second per attempt.
const workFactor = 18

// currentWorkFactor is low in test binaries, which make many backups.
func currentWorkFactor() int {
	if testing.Testing() {
		return 10
	}
	return workFactor
}

var (
	ErrPassphrase = errors.New("the passphrase is wrong")
	ErrTooShort   = fmt.Errorf("the passphrase needs at least %d characters", MinPassphrase)
	ErrNoBackup   = errors.New("this is not a Portlyn backup")
	ErrIncomplete = errors.New("the file is not complete")
)

// Manifest describes a backup. Secrets are the keys that the stored passwords
// and tokens are encrypted with, by the name of their variable.
type Manifest struct {
	Format     int               `json:"format"`
	Version    string            `json:"version"`
	Created    time.Time         `json:"created"`
	Migrations []string          `json:"migrations"`
	Secrets    map[string]string `json:"secrets"`
}

type line struct {
	Manifest *Manifest       `json:"manifest,omitempty"`
	Table    string          `json:"t,omitempty"`
	Row      map[string]cell `json:"r,omitempty"`
	End      *int            `json:"end,omitempty"`
}

// cell keeps apart what JSON would mix up.
type cell struct{ value any }

func (c cell) MarshalJSON() ([]byte, error) {
	switch value := c.value.(type) {
	case time.Time:
		return json.Marshal(map[string]string{"time": value.UTC().Format(time.RFC3339Nano)})
	case []byte:
		return json.Marshal(map[string]string{"bytes": base64.StdEncoding.EncodeToString(value)})
	default:
		return json.Marshal(value)
	}
}

func (c *cell) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	switch value := raw.(type) {
	case json.Number:
		if whole, err := value.Int64(); err == nil {
			c.value = whole
			return nil
		}
		number, err := value.Float64()
		c.value = number
		return err
	case map[string]any:
		if text, ok := value["time"].(string); ok {
			parsed, err := time.Parse(time.RFC3339Nano, text)
			c.value = parsed
			return err
		}
		if text, ok := value["bytes"].(string); ok {
			decoded, err := base64.StdEncoding.DecodeString(text)
			c.value = decoded
			return err
		}
		return fmt.Errorf("unknown value %s", data)
	default:
		c.value = raw
		return nil
	}
}

// Write sends a complete backup to out.
func Write(ctx context.Context, out io.Writer, db *gorm.DB, passphrase, version string, secrets map[string]string) error {
	if len([]rune(passphrase)) < MinPassphrase {
		return ErrTooShort
	}
	migrations, err := store.AppliedMigrations(ctx, db)
	if err != nil {
		return err
	}
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return err
	}
	recipient.SetWorkFactor(currentWorkFactor())
	encrypted, err := age.Encrypt(out, recipient)
	if err != nil {
		return err
	}
	compressed := gzip.NewWriter(encrypted)
	encoder := json.NewEncoder(compressed)
	encoder.SetEscapeHTML(false)

	manifest := Manifest{Format: formatVersion, Version: version, Created: time.Now().UTC(), Migrations: migrations, Secrets: secrets}
	if err := encoder.Encode(line{Manifest: &manifest}); err != nil {
		return err
	}
	records := 0
	if err := store.Dump(ctx, db, func(table string, row store.Row) error {
		records++
		cells := make(map[string]cell, len(row))
		for column, value := range row {
			cells[column] = cell{value}
		}
		return encoder.Encode(line{Table: table, Row: cells})
	}); err != nil {
		return err
	}
	if err := encoder.Encode(line{End: &records}); err != nil {
		return err
	}
	if err := compressed.Close(); err != nil {
		return err
	}
	return encrypted.Close()
}

// Reader is an opened backup.
type Reader struct {
	Manifest Manifest
	lines    *bufio.Scanner
	records  int
}

// Open checks the passphrase and reads the description.
func Open(in io.Reader, passphrase string) (*Reader, error) {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, ErrPassphrase
	}
	decrypted, err := age.Decrypt(in, identity)
	if err != nil {
		var mismatch *age.NoIdentityMatchError
		if errors.As(err, &mismatch) || errors.Is(err, age.ErrIncorrectIdentity) {
			return nil, ErrPassphrase
		}
		return nil, ErrNoBackup
	}
	plain, err := gzip.NewReader(decrypted)
	if err != nil {
		return nil, ErrNoBackup
	}
	reader := &Reader{lines: bufio.NewScanner(plain)}
	reader.lines.Buffer(make([]byte, 0, 1<<20), maxLine)
	first, err := reader.next()
	if err != nil || first.Manifest == nil {
		return nil, ErrNoBackup
	}
	if first.Manifest.Format > formatVersion {
		return nil, store.ErrNewerDump
	}
	reader.Manifest = *first.Manifest
	return reader, nil
}

func (r *Reader) next() (line, error) {
	var item line
	if !r.lines.Scan() {
		if err := r.lines.Err(); err != nil {
			return item, fmt.Errorf("%w: %v", ErrIncomplete, err)
		}
		return item, ErrIncomplete
	}
	return item, json.Unmarshal(r.lines.Bytes(), &item)
}

// Restore replaces the content of the database. When it fails, nothing changes.
func (r *Reader) Restore(ctx context.Context, db *gorm.DB) (records int, err error) {
	err = store.Load(ctx, db, r.Manifest.Migrations, func() (string, store.Row, error) {
		item, err := r.next()
		if err != nil {
			return "", nil, err
		}
		if item.End != nil {
			if *item.End != r.records {
				return "", nil, ErrIncomplete
			}
			return "", nil, io.EOF
		}
		r.records++
		row := make(store.Row, len(item.Row))
		for column, value := range item.Row {
			row[column] = value.value
		}
		return item.Table, row, nil
	})
	return r.records, err
}
