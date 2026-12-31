package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

const countryDatabaseBucket = "country_database"

// CountryDatabaseStore keeps uploaded files, so that every hub on the same
// database uses them. The key is the kind of file and its hash.
type CountryDatabaseStore struct {
	db *gorm.DB
}

func NewCountryDatabaseStore(db *gorm.DB) *CountryDatabaseStore {
	return &CountryDatabaseStore{db: db}
}

// Hashes returns the hash of each uploaded file by kind. Two uploads at the same
// time can leave two files of a kind, then the later one counts.
func (s *CountryDatabaseStore) Hashes(ctx context.Context) (map[string]string, error) {
	var keys []string
	if err := s.db.WithContext(ctx).Model(&domain.DistributedKV{}).Where("bucket = ?", countryDatabaseBucket).Order("id").Pluck("key", &keys).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		if kind, sum, ok := strings.Cut(key, ":"); ok {
			out[kind] = sum
		}
	}
	return out, nil
}

func (s *CountryDatabaseStore) Load(ctx context.Context, kind string) ([]byte, error) {
	var row domain.DistributedKV
	err := s.ofKind(s.db.WithContext(ctx), kind).Last(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return row.Value, err
}

func (s *CountryDatabaseStore) Save(ctx context.Context, kind, sum string, content []byte) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.ofKind(tx, kind).Delete(&domain.DistributedKV{}).Error; err != nil {
			return err
		}
		return tx.Create(&domain.DistributedKV{
			Bucket:     countryDatabaseBucket,
			Key:        kind + ":" + sum,
			Value:      content,
			ModifiedAt: time.Now().UTC(),
		}).Error
	})
}

func (s *CountryDatabaseStore) Clear(ctx context.Context) error {
	return s.db.WithContext(ctx).Where("bucket = ?", countryDatabaseBucket).Delete(&domain.DistributedKV{}).Error
}

func (s *CountryDatabaseStore) ofKind(db *gorm.DB, kind string) *gorm.DB {
	return db.Where("bucket = ? AND key LIKE ?", countryDatabaseBucket, kind+":%")
}
