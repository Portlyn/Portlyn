package store

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"portlyn/internal/config"
	"portlyn/internal/domain"
)

func TestTroubleNamesWhatIsWrongWithTheDatabase(t *testing.T) {
	for want, errs := range map[string][]error{
		TroubleFull:     {&pgconn.PgError{Code: "53100"}},
		TroubleReadOnly: {&pgconn.PgError{Code: "25006"}},
		TroubleAway:     {&pgconn.PgError{Code: "57P03"}, &pgconn.PgError{Code: "53300"}, &net.OpError{Op: "dial", Err: errors.New("connection refused")}},
		"":              {nil, ErrNotFound, &pgconn.PgError{Code: "23505"}, errors.New("no such column")},
	} {
		for _, err := range errs {
			if err != nil {
				err = fmt.Errorf("save: %w", err)
			}
			if got := Trouble(err); got != want {
				t.Errorf("%v: %q, want %q", err, got, want)
			}
		}
	}
}

func TestTroubleOfSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	db, err := NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var pages int
	if err := db.Raw("PRAGMA page_count").Scan(&pages).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(fmt.Sprintf("PRAGMA max_page_count = %d", pages)).Error; err != nil {
		t.Fatal(err)
	}
	for i := range 2000 {
		if err = db.Create(&domain.Group{Name: fmt.Sprintf("group %d", i)}).Error; err != nil {
			break
		}
	}
	if Trouble(err) != TroubleFull {
		t.Errorf("full: %v", err)
	}
	if err := db.Exec("PRAGMA query_only = ON").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.Group{Name: "late"}).Error; Trouble(err) != TroubleReadOnly {
		t.Errorf("read only: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
	_ = os.Remove(path)
}
