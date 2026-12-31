package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

const (
	legacyInvalidUTF8Marker = string(rune(0xFDD0))
	legacyInvalidUTF8Escape = `\` + "ufffd"

	auditIndexedLength = 512
	auditKeyMark       = "key"
)

// ErrAuditKey means that the entries were signed with another key than ours.
var ErrAuditKey = errors.New("the audit log was signed with another AUDIT_HMAC_SECRET, hubs on one database need the same keys")

// sanitizeAuditLog makes an entry what every database gives back unchanged.
func sanitizeAuditLog(item *domain.AuditLog) {
	for _, value := range auditTexts(item) {
		*value = storableText(*value)
	}
	// PostgreSQL cannot index values of any length.
	for _, value := range []*string{&item.RequestID, &item.Action, &item.ResourceType, &item.Method, &item.Host, &item.RemoteAddr, &item.UserAgent} {
		if utf8.RuneCountInString(*value) > auditIndexedLength {
			*value = string([]rune(*value)[:auditIndexedLength])
		}
	}
	// PostgreSQL keeps microseconds, a finer time would not match its hash anymore.
	item.Timestamp = item.Timestamp.Truncate(time.Microsecond)
}

func auditTexts(item *domain.AuditLog) []*string {
	return []*string{&item.RequestID, &item.Action, &item.ResourceType, &item.Method, &item.Host, &item.Path, &item.RemoteAddr, &item.UserAgent, &item.Details}
}

// storableText replaces what PostgreSQL refuses in a text.
func storableText(value string) string {
	return strings.ReplaceAll(replaceInvalidUTF8(value, string(utf8.RuneError)), "\x00", string(utf8.RuneError))
}

func verifyAuditChainSegment(key []byte, prevHash string, items []domain.AuditLog) (string, error) {
	matches := make([]bool, len(items))
	workers := min(runtime.GOMAXPROCS(0), len(items))
	var running sync.WaitGroup
	for worker := range workers {
		running.Go(func() {
			for i := worker; i < len(items); i += workers {
				matches[i] = auditHashMatches(key, &items[i])
			}
		})
	}
	running.Wait()
	for i := range items {
		item := &items[i]
		if item.PrevHash != prevHash {
			return "", fmt.Errorf("audit chain mismatch at id %d", item.ID)
		}
		if !matches[i] {
			return "", fmt.Errorf("audit hash mismatch at id %d", item.ID)
		}
		prevHash = item.Hash
	}
	return prevHash, nil
}

func auditHashMatches(key []byte, item *domain.AuditLog) bool {
	want, err := hex.DecodeString(item.Hash)
	if err != nil {
		return false
	}
	for _, encoded := range auditEncodings(item) {
		if signedWithin(key, encoded, item.Timestamp, want) {
			return true
		}
	}
	return false
}

// auditEncodings returns the ways in which versions up to 1.7 can have encoded
// an entry before they signed it. Characters that a text cannot hold were
// signed as they came and may have been replaced since.
func auditEncodings(item *domain.AuditLog) [][]byte {
	encode := func(item *domain.AuditLog, invalid string) []byte {
		encoded, _ := json.Marshal(auditHashPayload(item.PrevHash, item, invalid))
		return encoded
	}
	out := [][]byte{encode(item, string(utf8.RuneError))}
	replaced := false
	zeros := *item
	for _, value := range auditTexts(&zeros) {
		replaced = replaced || strings.ContainsRune(*value, utf8.RuneError)
		*value = strings.ReplaceAll(*value, string(utf8.RuneError), "\x00")
	}
	if !replaced {
		return out
	}
	marked := *item
	for _, value := range auditTexts(&marked) {
		*value = strings.ReplaceAll(replaceInvalidUTF8(*value, legacyInvalidUTF8Marker), string(utf8.RuneError), legacyInvalidUTF8Marker)
	}
	legacy := bytes.ReplaceAll(encode(&marked, legacyInvalidUTF8Marker), []byte(legacyInvalidUTF8Marker), []byte(legacyInvalidUTF8Escape))
	return append(out, legacy, encode(&zeros, "\x00"))
}

// signedWithin accepts the stored time and, when it has no nanoseconds, the
// other times within its microsecond: versions up to 1.7 signed nanoseconds that
// PostgreSQL does not keep. Every try still needs the key.
func signedWithin(key, encoded []byte, stored time.Time, want []byte) bool {
	before, after, found := bytes.Cut(encoded, []byte(`"timestamp":"`))
	if !found {
		return false
	}
	_, after, _ = bytes.Cut(after, []byte(`"`))
	start := hmac.New(sha256.New, key)
	_, _ = start.Write(before)
	_, _ = start.Write([]byte(`"timestamp":"`))

	tries := 1
	if stored.Nanosecond()%int(time.Microsecond) == 0 {
		tries = int(time.Microsecond)
	}
	var sum, text []byte
	for i := range tries {
		mac := cloneHash(start)
		text = stored.UTC().Add(time.Duration(i)).AppendFormat(text[:0], time.RFC3339Nano)
		_, _ = mac.Write(append(text, '"'))
		_, _ = mac.Write(after)
		if sum = mac.Sum(sum[:0]); hmac.Equal(sum, want) {
			return true
		}
	}
	return false
}

func cloneHash(from hash.Hash) hash.Hash {
	copied, err := from.(hash.Cloner).Clone()
	if err != nil {
		panic(err)
	}
	return copied
}

// VerifyChain checks every entry. It says so when the key is the reason that
// they do not match.
func (s *AuditStore) VerifyChain(ctx context.Context) (AuditChainResult, error) {
	result, err := s.verifyChain(ctx)
	if err != nil && ctx.Err() == nil {
		// Old entries may have been removed since the start.
		if now, nowErr := s.Checkpoint(ctx); nowErr == nil && now != nil && now.LastID > result.AnchorID {
			result, err = s.verifyChain(ctx)
		}
	}
	mark, markErr := s.keyMark(ctx)
	if markErr != nil {
		return result, errors.Join(err, markErr)
	}
	ours := s.ownKeyMark()
	switch {
	case mark == "" && err == nil, mark != ours && err == nil && result.Verified > 0:
		return result, saveAuditKeyMark(s.db.WithContext(ctx), ours)
	case mark != "" && mark != ours:
		return result, ErrAuditKey
	}
	return result, err
}

func (s *AuditStore) ownKeyMark() string {
	return signAuditPayload(s.hmacKey, []byte("audit key"))
}

func (s *AuditStore) keyMark(ctx context.Context) (string, error) {
	var row domain.DistributedKV
	err := s.db.WithContext(ctx).Where("bucket = ? AND key = ?", auditCheckpointBucket, auditKeyMark).Limit(1).Find(&row).Error
	return string(row.Value), err
}

func saveAuditKeyMark(tx *gorm.DB, mark string) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "bucket"}, {Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "modified_at"}),
	}).Create(&domain.DistributedKV{
		Bucket:     auditCheckpointBucket,
		Key:        auditKeyMark,
		Value:      []byte(mark),
		ModifiedAt: time.Now().UTC(),
	}).Error
}
