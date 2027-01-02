package store

import (
	"context"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestParallelQueriesDoNotBlockATransaction(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var readers sync.WaitGroup
	done := make(chan error, 1)
	go func() {
		done <- db.Transaction(func(tx *gorm.DB) error {
			for range 2 {
				readers.Go(func() {
					var item domain.Domain
					db.Where("name = ? AND type = ?", "example.com", "root").Limit(1).Find(&item)
				})
			}
			// Both wait for the only connection now.
			time.Sleep(100 * time.Millisecond)
			return tx.Where("name = ? AND owner = ?", "a", "b").Delete(&domain.DistributedLock{}).Error
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		readers.Wait()
	case <-time.After(10 * time.Second):
		t.Fatal("the transaction never ends")
	}
}

func TestTheLogOfTheDatabaseHasNoValues(t *testing.T) {
	db := newMigrationTestDB(t)
	filter, ok := db.Logger.(gorm.ParamsFilter)
	if !ok {
		t.Fatal("the logger does not filter")
	}
	if _, values := filter.ParamsFilter(context.Background(), "INSERT INTO users (password_hash) VALUES (?)", "secret-hash"); len(values) != 0 {
		t.Fatalf("the log would show %v", values)
	}
}
