package accesslog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	defaultMaxBytes = 1 << 30
	retryAfter      = 10 * time.Second
	// lateBy is how much older than its file a request may be. Requests around
	// midnight do not arrive in order.
	lateBy = time.Hour
)

var errPaused = errors.New("waiting before the next attempt")

// fileStore appends requests to the file of the day.
type fileStore struct {
	dir       string
	maxBytes  int64
	partBytes int64
	logger    *slog.Logger

	tidying sync.Mutex

	mu      sync.Mutex
	current segment
	packing segment
	file    *os.File
	buffer  *bufio.Writer
	size    int64
	blocks  []block
	open    *block
	retryAt time.Time
	changed chan struct{}
}

func openFileStore(dir string, maxBytes int64, logger *slog.Logger) (*fileStore, error) {
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	probe, err := os.CreateTemp(dir, ".probe")
	if err != nil {
		return nil, err
	}
	_ = probe.Close()
	if err := os.Remove(probe.Name()); err != nil {
		return nil, err
	}
	s := &fileStore{dir: dir, maxBytes: maxBytes, partBytes: maxBytes / 8, logger: logger, changed: make(chan struct{})}
	segments, err := listSegments(dir)
	if err != nil {
		return nil, err
	}
	if len(segments) > 0 {
		if last := segments[len(segments)-1]; last.plain && !last.packed {
			if err := s.resume(last.segment); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

func (s *fileStore) path(seg segment, suffix string) string {
	return filepath.Join(s.dir, seg.name()+suffix)
}

func (s *fileStore) append(entry Entry, line []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.turn(entry.Time); err != nil {
		if errors.Is(err, errPaused) {
			return nil
		}
		return s.abandon(err)
	}
	if s.open != nil && s.open.startsNew(entry.Time) {
		if err := s.seal(); err != nil {
			return s.abandon(err)
		}
	}
	if s.open == nil {
		s.open = newBlock(s.size)
	}
	size := int64(len(line)) + 1
	if _, err := s.buffer.Write(line); err != nil {
		return s.abandon(err)
	}
	if err := s.buffer.WriteByte('\n'); err != nil {
		return s.abandon(err)
	}
	s.size += size
	s.open.add(entry, size)
	return nil
}

// turn makes sure that the right file is open.
func (s *fileStore) turn(at time.Time) error {
	day := dayOf(at)
	if s.file != nil {
		begin, _ := time.Parse(time.DateOnly, s.current.day)
		late := day < s.current.day && at.After(begin.Add(-lateBy))
		if (day == s.current.day || late) && s.size < s.partBytes {
			return nil
		}
		if late {
			day = s.current.day
		}
		if err := s.finish(); err != nil {
			return err
		}
	}
	if time.Now().Before(s.retryAt) {
		return errPaused
	}
	next, err := s.nextSegment(day)
	if err != nil {
		return err
	}
	return s.resume(next)
}

func (s *fileStore) nextSegment(day string) (segment, error) {
	segments, err := listSegments(s.dir)
	if err != nil {
		return segment{}, err
	}
	next := segment{day: day}
	for _, item := range segments {
		if item.day != day {
			continue
		}
		next = item.segment
		if item.packed || item.segment == s.packing || item.bytes >= s.partBytes {
			next.part++
		}
	}
	return next, nil
}

// resume continues a plain file. What the index does not cover yet is read
// again, and a line that a crash cut off goes away.
func (s *fileStore) resume(seg segment) error {
	file, err := os.OpenFile(s.path(seg, plainSuffix), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		_ = file.Close()
		return fmt.Errorf("continue %s: %w", seg.name(), err)
	}
	info, err := file.Stat()
	if err != nil {
		return fail(err)
	}
	blocks, packed, err := readIndex(s.dir, seg)
	stale := packed || endOf(blocks) > info.Size()
	if stale {
		blocks = nil
	}
	rest, scanErr := scanBlocks(file, endOf(blocks))
	if scanErr != nil {
		return fail(scanErr)
	}
	if stale || len(rest) > 1 || err != nil && !errors.Is(err, os.ErrNotExist) {
		all := append(blocks, rest...)
		if err := writeIndex(s.dir, seg, all[:len(all)-min(1, len(rest))]); err != nil {
			return fail(err)
		}
	}
	s.open = nil
	if len(rest) > 0 {
		blocks = append(blocks, rest[:len(rest)-1]...)
		s.open = &rest[len(rest)-1]
	}
	size := endOf(blocks)
	if s.open != nil {
		size += s.open.Len
	}
	if size < info.Size() {
		if err := file.Truncate(size); err != nil {
			return fail(err)
		}
	}
	s.current, s.file, s.blocks, s.size = seg, file, blocks, size
	s.buffer = bufio.NewWriterSize(file, 64<<10)
	return nil
}

// seal ends the open block and adds it to the index.
func (s *fileStore) seal() error {
	if s.open == nil {
		return nil
	}
	if err := s.buffer.Flush(); err != nil {
		return err
	}
	s.open.shorten()
	line, err := json.Marshal(s.open)
	if err != nil {
		return err
	}
	index, err := os.OpenFile(s.path(s.current, indexSuffix), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, err = index.Write(append(line, '\n'))
	if err := errors.Join(err, index.Close()); err != nil {
		return err
	}
	s.blocks, s.open = append(s.blocks, *s.open), nil
	return nil
}

func (s *fileStore) finish() error {
	if s.file == nil {
		return nil
	}
	err := errors.Join(s.seal(), s.file.Close())
	s.file, s.buffer, s.blocks, s.open, s.size = nil, nil, nil, nil, 0
	s.current = segment{}
	return err
}

// abandon gives up on the open file after an error. Later the file itself says
// what arrived.
func (s *fileStore) abandon(err error) error {
	if s.file != nil {
		_ = s.file.Close()
	}
	s.file, s.buffer, s.blocks, s.open, s.size = nil, nil, nil, nil, 0
	s.current = segment{}
	s.retryAt = time.Now().Add(retryAfter)
	return err
}

func (s *fileStore) flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.changed)
	s.changed = make(chan struct{})
	if s.buffer == nil {
		return nil
	}
	if err := s.buffer.Flush(); err != nil {
		return s.abandon(err)
	}
	return nil
}

func (s *fileStore) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.buffer != nil {
		_ = s.buffer.Flush()
		_ = s.file.Close()
	}
	s.file, s.buffer = nil, nil
}

// tidy ends the file of yesterday, compresses finished files and removes what
// is too old or too much.
func (s *fileStore) tidy(now time.Time, days int) error {
	s.tidying.Lock()
	defer s.tidying.Unlock()
	today := dayOf(now)
	s.mu.Lock()
	var problems []error
	if s.file != nil && s.current.day < today && now.Sub(now.UTC().Truncate(24*time.Hour)) > time.Minute {
		problems = append(problems, s.finish())
	}
	s.mu.Unlock()

	segments, err := listSegments(s.dir)
	if err != nil {
		return errors.Join(append(problems, err)...)
	}
	oldest := dayOf(now.AddDate(0, 0, 1-max(days, 1)))
	for _, item := range segments {
		if !s.claim(item.segment) {
			continue
		}
		var err error
		switch {
		case item.day < oldest:
			err = removeSegment(s.dir, item.segment)
		default:
			err = s.repack(item)
		}
		s.claim(segment{})
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", item.name(), err))
		}
	}
	return errors.Join(append(problems, s.makeRoom())...)
}

// claim keeps the writer away from a finished segment. It fails for the one
// that is being written.
func (s *fileStore) claim(seg segment) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seg.day != "" && seg == s.current {
		return false
	}
	s.packing = seg
	return true
}

func (s *fileStore) repack(item stored) error {
	if !item.plain && !item.packed {
		return removeSegment(s.dir, item.segment)
	}
	if !item.plain {
		blocks, packed, err := readIndex(s.dir, item.segment)
		if err == nil && packed && len(blocks) > 0 {
			return nil
		}
		if err := unpack(s.dir, item.segment); err != nil {
			return err
		}
		if _, err := os.Stat(s.path(item.segment, plainSuffix)); err != nil {
			return nil
		}
	}
	return pack(s.dir, item.segment)
}

func (s *fileStore) makeRoom() error {
	segments, err := listSegments(s.dir)
	if err != nil {
		return err
	}
	var total int64
	for _, item := range segments {
		total += item.bytes
	}
	for _, item := range segments {
		if total <= s.maxBytes {
			return nil
		}
		if !s.claim(item.segment) {
			continue
		}
		err := removeSegment(s.dir, item.segment)
		s.claim(segment{})
		if err != nil {
			return err
		}
		total -= item.bytes
	}
	return nil
}

func (s *fileStore) usage() (bytes int64, since time.Time) {
	segments, err := listSegments(s.dir)
	if err != nil || len(segments) == 0 {
		return 0, time.Time{}
	}
	for _, item := range segments {
		bytes += item.bytes
	}
	since, _ = time.Parse(time.DateOnly, segments[0].day)
	return bytes, since
}
