package store

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

var ErrNotFound = errors.New("resource not found")
var ErrConflict = errors.New("resource conflict")
var ErrAlreadyUsed = errors.New("resource already used")
var ErrStale = errors.New("resource changed concurrently")
var ErrInUse = errors.New("still in use")

// conflict turns the refusal of a unique index into ErrConflict.
func conflict(err error) error {
	if err == nil {
		return nil
	}
	var refused *pgconn.PgError
	if (errors.As(err, &refused) && refused.Code == "23505") || strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrConflict
	}
	return err
}

// inUse names what still refers to a row, so it is not deleted.
func inUse(tx *gorm.DB, model any, nameColumn, foreignKey string, id uint) error {
	var names []string
	if err := tx.Model(model).Where(foreignKey+" = ?", id).Order(nameColumn).Pluck(nameColumn, &names).Error; err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("%w by %s", ErrInUse, strings.Join(names, ", "))
}

// deleteRow deletes a row together with everything that only exists because of it.
func deleteRow(db *gorm.DB, item any, id uint, foreignKey string, dependents ...any) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, dependent := range dependents {
			if err := tx.Where(foreignKey+" = ?", id).Delete(dependent).Error; err != nil {
				return err
			}
		}
		result := tx.Delete(item, id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
}
