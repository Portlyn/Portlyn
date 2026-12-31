package backup

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNightlyCopies(t *testing.T) {
	db := sqliteDatabase(t)
	fill(t, db)
	dir := filepath.Join(t.TempDir(), "backups")
	keeper := NewKeeper(KeeperOptions{DB: db, Dir: dir, Keep: 2, Passphrase: passphrase, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	look := func(at string) []File {
		t.Helper()
		now, err := time.ParseInLocation("2006-01-02 15:04", at, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		keeper.look(context.Background(), now)
		files, err := keeper.List()
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	for _, step := range []struct {
		at     string
		copies int
	}{{"2026-12-31 14:00", 1}, {"2026-12-31 23:00", 1}, {"2027-01-01 02:50", 1}, {"2027-01-01 03:05", 2}, {"2027-01-03 12:00", 2}} {
		if files := look(step.at); len(files) != step.copies {
			t.Fatalf("%s: %+v", step.at, files)
		}
	}
	files := look("2027-01-03 12:10")
	if got := files[1].Created.Local().Format("2006-01-02"); got != "2027-01-01" {
		t.Fatalf("the oldest copy stayed: %+v", files)
	}
	info, err := os.Stat(filepath.Join(dir, files[0].Name))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	content, err := os.Open(filepath.Join(dir, files[0].Name))
	if err != nil {
		t.Fatal(err)
	}
	defer content.Close()
	if _, err := Open(content, passphrase); err != nil {
		t.Fatal(err)
	}
}

func TestAFailedCopyLeavesNothingBehind(t *testing.T) {
	db := sqliteDatabase(t)
	dir := t.TempDir()
	keeper := NewKeeper(KeeperOptions{DB: db, Dir: dir, Keep: 2, Passphrase: "short", Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	keeper.look(context.Background(), time.Now())
	entries, _ := os.ReadDir(dir)
	if keeper.Failure() == "" || len(entries) != 0 {
		t.Fatalf("%q %v", keeper.Failure(), entries)
	}
}
