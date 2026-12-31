package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"golang.org/x/term"
	"gorm.io/gorm"

	"portlyn/internal/backup"
	"portlyn/internal/config"
	"portlyn/internal/store"
)

const passphraseVariable = "PORTLYN_BACKUP_PASSPHRASE"

// enterDataDirectory lets a command find the settings of an installed hub from
// anywhere.
func enterDataDirectory() error {
	const installed = "/var/lib/portlyn"
	if _, err := os.Stat(".env"); err == nil || os.Getenv("JWT_SECRET") != "" {
		return nil
	}
	for _, name := range []string{".env", "keys.env"} {
		if _, err := os.Stat(filepath.Join(installed, name)); err == nil {
			return os.Chdir(installed)
		}
	}
	return nil
}

func runBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	target := "portlyn-" + time.Now().Format("20060102-150405") + ".backup"
	if fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	cfg, db, err := openForMaintenance(config.Load)
	if err != nil {
		return err
	}
	defer closeDatabase(db)
	passphrase, err := newPassphrase()
	if err != nil {
		return err
	}
	if err := backup.WriteFile(context.Background(), target, db, passphrase, version, cfg.Secrets()); err != nil {
		return err
	}
	fmt.Println("Written to", target)
	return nil
}

func runRestore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	yes := fs.Bool("yes", false, "do not ask before the current data is replaced")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: portlyn restore [--yes] <file>")
	}
	source, err := filepath.Abs(fs.Arg(0))
	if err != nil {
		return err
	}
	cfg, db, err := openForMaintenance(config.LoadForStart)
	if err != nil {
		return err
	}
	defer closeDatabase(db)
	if answers(cfg.HTTPAddr) {
		return errors.New("Portlyn is still running. Stop it first, then run this again")
	}

	reader, file, passphrase, err := openBackup(source, cfg.BackupPassword())
	if err != nil {
		return err
	}
	defer file.Close()
	fmt.Printf("Backup from %s, version %s.\n", reader.Manifest.Created.Local().Format("2006-01-02 15:04"), reader.Manifest.Version)
	if !*yes && !confirmed("Replace everything in the current database?") {
		return errors.New("nothing was changed")
	}

	ctx := context.Background()
	if db.Migrator().HasTable("users") {
		before := filepath.Join(cfg.BackupDir, "before-restore-"+time.Now().Format("20060102-150405")+".backup")
		if err := backup.WriteFile(ctx, before, db, passphrase, version, cfg.Secrets()); err != nil {
			return fmt.Errorf("keep a copy of the current data: %w", err)
		}
		sameOwnerAsDirectory(cfg.BackupDir, before)
		kept, _ := filepath.Abs(before)
		fmt.Println("The current data was kept in", kept)
	}
	records, err := reader.Restore(ctx, db)
	if err != nil {
		return fmt.Errorf("nothing was changed: %w", err)
	}
	if cfg.DatabaseDriver == "sqlite" {
		sameOwnerAsDirectory(cfg.DatabasePath)
	}
	fmt.Printf("Restored %d records.\n", records)
	return applySecrets(cfg.Secrets(), reader.Manifest.Secrets)
}

func confirmed(question string) bool {
	fmt.Print(question + " [y/N]: ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(answer)))
}

func openForMaintenance(load func() (config.Config, error)) (config.Config, *gorm.DB, error) {
	if err := enterDataDirectory(); err != nil {
		return config.Config{}, nil, err
	}
	cfg, err := load()
	if err != nil {
		return cfg, nil, fmt.Errorf("load config: %w", err)
	}
	db, err := store.NewDatabase(cfg)
	if err != nil {
		return cfg, nil, fmt.Errorf("open database: %w", err)
	}
	return cfg, db, nil
}

func closeDatabase(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}

func answers(addr string) bool {
	client := http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(ownAPIURL(addr) + "/livez")
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// openBackup tries the passphrase of the nightly copies before it asks.
func openBackup(path, local string) (*backup.Reader, *os.File, string, error) {
	candidates := []string{os.Getenv(passphraseVariable), local}
	for i := 0; ; i++ {
		var passphrase string
		if i < len(candidates) {
			passphrase = candidates[i]
			if passphrase == "" {
				continue
			}
		} else {
			typed, err := readPassphrase("Passphrase: ")
			if err != nil {
				return nil, nil, "", err
			}
			passphrase = typed
		}
		file, err := os.Open(path)
		if err != nil {
			return nil, nil, "", err
		}
		reader, err := backup.Open(file, passphrase)
		if err == nil {
			return reader, file, passphrase, nil
		}
		_ = file.Close()
		if !errors.Is(err, backup.ErrPassphrase) || i >= len(candidates)+2 {
			return nil, nil, "", err
		}
		if i >= len(candidates) {
			fmt.Fprintln(os.Stderr, "The passphrase is wrong.")
		}
	}
}

func newPassphrase() (string, error) {
	if value := os.Getenv(passphraseVariable); value != "" {
		return value, nil
	}
	first, err := readPassphrase("Passphrase for the backup: ")
	if err != nil {
		return "", err
	}
	if len([]rune(first)) < backup.MinPassphrase {
		return "", backup.ErrTooShort
	}
	second, err := readPassphrase("Again: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("the two passphrases differ")
	}
	return first, nil
}

func readPassphrase(label string) (string, error) {
	input := int(os.Stdin.Fd())
	if !term.IsTerminal(input) {
		return "", fmt.Errorf("set %s when there is no terminal", passphraseVariable)
	}
	fmt.Fprint(os.Stderr, label)
	typed, err := term.ReadPassword(input)
	fmt.Fprintln(os.Stderr)
	return string(typed), err
}

// applySecrets makes the hub use the keys that the restored data was encrypted
// with.
func applySecrets(current, restored map[string]string) error {
	changed := map[string]string{}
	for _, name := range append(slices.Clone(generatedSecretKeys), "DATA_ENCRYPTION_LEGACY_SECRETS") {
		if value, ok := restored[name]; ok && value != current[name] {
			changed[name] = value
		}
	}
	if len(changed) == 0 {
		fmt.Println("Start Portlyn again.")
		return nil
	}
	if inUse, err := godotenv.Read(config.KeysPath()); err == nil && inUse["DATA_ENCRYPTION_SECRET"] == current["DATA_ENCRYPTION_SECRET"] {
		if err := config.WriteKeys(config.KeysPath(), restored); err != nil {
			return fmt.Errorf("the data is restored, but its keys could not be written: %w", err)
		}
		sameOwnerAsDirectory(config.KeysPath())
		fmt.Println("Start Portlyn again.")
		return nil
	}
	if inUse, err := godotenv.Read(".env"); err == nil {
		fromFile := true
		for name := range changed {
			fromFile = fromFile && inUse[name] == current[name]
		}
		if fromFile {
			if err := replaceInEnvFile(".env", changed); err == nil {
				path, _ := filepath.Abs(".env")
				fmt.Printf("The keys of the backup are now in %s. Start Portlyn again.\n", path)
				return nil
			}
		}
	}
	fmt.Println("Set these values where Portlyn gets its settings from, for Docker in the .env file, then start it again:")
	fmt.Println()
	for _, name := range append(slices.Clone(generatedSecretKeys), "DATA_ENCRYPTION_LEGACY_SECRETS") {
		if value, ok := changed[name]; ok {
			fmt.Printf("%s=%s\n", name, value)
		}
	}
	return nil
}

func replaceInEnvFile(path string, values map[string]string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(content), "\n"), "\n")
	open := map[string]string{}
	for name, value := range values {
		open[name] = value
	}
	for i, line := range lines {
		name, _, found := strings.Cut(line, "=")
		name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "export "))
		if value, change := values[name]; found && change {
			lines[i] = name + "=" + value
			delete(open, name)
		}
	}
	for _, name := range append(slices.Clone(generatedSecretKeys), "DATA_ENCRYPTION_LEGACY_SECRETS") {
		if value, missing := open[name]; missing && value != "" {
			lines = append(lines, name+"="+value)
		}
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), info.Mode().Perm())
}
