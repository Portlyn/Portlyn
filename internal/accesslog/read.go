package accesslog

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"time"
)

const (
	pageLimit  = 1000
	pageBytes  = 256 << 20
	pageTime   = 2 * time.Second
	refusedTop = 10
)

// Page is a stretch of the log, newest first.
type Page struct {
	Items []Entry
	// Next is where older requests continue. It is set as well when the search
	// took too long, then Reached says how far it got.
	Next    string
	Reached time.Time
	// Newest is the end of the log, to ask for what came afterwards.
	Newest string
}

type span struct {
	before, after *Cursor
}

// budget limits the work of one request.
type budget struct {
	bytes int64
	until time.Time
}

func (b *budget) spent() bool {
	return b != nil && (b.bytes <= 0 || time.Now().After(b.until))
}

type source interface {
	end() Cursor
	scan(ctx context.Context, f Filter, span span, limit *budget, visit func(Entry, Cursor) bool) (*Cursor, time.Time, error)
}

func (r *Recorder) source() source {
	if r.files != nil {
		return r.files
	}
	return r.memory
}

// Read returns up to limit requests before one cursor and after another. Both
// may be empty.
func (r *Recorder) Read(ctx context.Context, f Filter, before, after string, limit int) (Page, error) {
	if r == nil {
		return Page{}, nil
	}
	if limit <= 0 || limit > pageLimit {
		limit = 200
	}
	from := r.source()
	// Taken first, so that nothing between the two is lost.
	page := Page{Newest: from.end().String()}
	var span span
	if cursor, ok := ParseCursor(before); ok {
		span.before = &cursor
	}
	if cursor, ok := ParseCursor(after); ok {
		span.after = &cursor
	}
	err := oneOfFew(ctx, r.scans, func() error {
		work := &budget{bytes: pageBytes, until: time.Now().Add(pageTime)}
		next, reached, err := from.scan(ctx, f, span, work, func(entry Entry, _ Cursor) bool {
			page.Items = append(page.Items, entry)
			return len(page.Items) < limit
		})
		if next != nil {
			page.Next, page.Reached = next.String(), reached
		}
		return err
	})
	return page, err
}

// List returns the latest requests.
func (r *Recorder) List(filter Filter, limit int) []Entry {
	page, _ := r.Read(context.Background(), filter, "", "", limit)
	return page.Items
}

// Each hands out all matching requests, newest first, until visit returns false.
func (r *Recorder) Each(ctx context.Context, f Filter, visit func(Entry) bool) error {
	if r == nil {
		return nil
	}
	return oneOfFew(ctx, r.exports, func() error {
		_, _, err := r.source().scan(ctx, f, span{}, nil, func(entry Entry, _ Cursor) bool { return visit(entry) })
		return err
	})
}

// oneOfFew keeps searches from taking the whole machine. Exports have places of
// their own, because they last as long as the download.
func oneOfFew(ctx context.Context, places chan struct{}, work func() error) error {
	select {
	case places <- struct{}{}:
		defer func() { <-places }()
		return work()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Changed is closed with the next request.
func (r *Recorder) Changed() <-chan struct{} {
	if r == nil {
		return nil
	}
	if r.files != nil {
		r.files.mu.Lock()
		defer r.files.mu.Unlock()
		return r.files.changed
	}
	r.memory.mu.RLock()
	defer r.memory.mu.RUnlock()
	return r.memory.changed
}

// live is the segment that is being written, as it is right now.
type live struct {
	segment
	blocks []block
}

func (s *fileStore) live() (live, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil || s.buffer.Flush() != nil {
		return live{}, false
	}
	blocks := slices.Clip(s.blocks)
	if s.open != nil {
		blocks = append(blocks, s.open.clone())
	}
	return live{s.current, blocks}, true
}

func (s *fileStore) end() Cursor {
	if now, ok := s.live(); ok {
		return Cursor{now.segment, endOf(now.blocks)}
	}
	segments, err := listSegments(s.dir)
	if err != nil || len(segments) == 0 {
		return Cursor{segment: segment{day: "0"}}
	}
	last := segments[len(segments)-1].segment
	blocks, _, _ := readIndex(s.dir, last)
	return Cursor{last, endOf(blocks)}
}

// openSegment is a segment while it is read.
type openSegment struct {
	blocks []block
	packed bool
	file   *os.File
}

func (s *fileStore) openSegment(seg segment, now live) (*openSegment, error) {
	if seg == now.segment {
		if file, err := os.Open(s.path(seg, plainSuffix)); err == nil {
			return &openSegment{blocks: now.blocks, file: file}, nil
		}
	}
	var err error
	// The file may have been compressed between reading the index and opening it.
	for range 2 {
		out := &openSegment{}
		if out.blocks, out.packed, err = readIndex(s.dir, seg); err != nil {
			return nil, err
		}
		suffix := plainSuffix
		if out.packed {
			suffix = packedSuffix
		}
		if out.file, err = os.Open(s.path(seg, suffix)); err == nil {
			return out, nil
		}
	}
	return nil, err
}

// read returns the part of a block between two places of the plain file.
func (o *openSegment) read(b block, from, to int64) ([]byte, error) {
	if !o.packed {
		data := make([]byte, to-from)
		_, err := o.file.ReadAt(data, from)
		return data, err
	}
	reader, err := gzip.NewReader(io.NewSectionReader(o.file, b.PackedAt, b.Packed))
	if err != nil {
		return nil, err
	}
	data := make([]byte, b.Len)
	if _, err := io.ReadFull(reader, data); err != nil {
		return nil, err
	}
	return data[from-b.At : to-b.At], nil
}

func (s *fileStore) scan(ctx context.Context, f Filter, span span, limit *budget, visit func(Entry, Cursor) bool) (*Cursor, time.Time, error) {
	now, _ := s.live()
	segments, err := listSegments(s.dir)
	if err != nil {
		return nil, time.Time{}, err
	}
	search := search{filter: f, needles: f.needles(), span: span, limit: limit, visit: visit}
	for _, item := range slices.Backward(segments) {
		if span.before != nil && item.compare(span.before.segment) > 0 || !f.Before.IsZero() && item.day > dayOf(f.Before) {
			continue
		}
		if span.after != nil && item.compare(span.after.segment) < 0 || !f.Since.IsZero() && item.day < dayOf(f.Since.Add(-lateBy)) {
			break
		}
		opened, err := s.openSegment(item.segment, now)
		if err != nil {
			// Removed meanwhile, or the index is being repaired.
			continue
		}
		next, err := search.segment(ctx, item.segment, opened)
		_ = opened.file.Close()
		if next != nil || err != nil {
			return next, search.reached, err
		}
	}
	return nil, search.reached, nil
}

type search struct {
	filter  Filter
	needles [][]byte
	span    span
	limit   *budget
	visit   func(Entry, Cursor) bool
	reached time.Time
}

func (s *search) segment(ctx context.Context, seg segment, opened *openSegment) (*Cursor, error) {
	for _, b := range slices.Backward(opened.blocks) {
		from, to := b.At, b.At+b.Len
		if s.span.before != nil && s.span.before.segment == seg {
			to = min(to, s.span.before.at)
		}
		if s.span.after != nil && s.span.after.segment == seg {
			from = max(from, s.span.after.at)
		}
		if from >= to || !b.mayMatch(s.filter) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if s.limit.spent() {
			return &Cursor{seg, to}, nil
		}
		data, err := opened.read(b, from, to)
		if err != nil {
			if errors.Is(err, os.ErrClosed) {
				return nil, err
			}
			continue
		}
		if s.limit != nil {
			s.limit.bytes -= b.Len
		}
		if at, stopped := s.lines(seg, data, from); stopped {
			return &Cursor{seg, at}, nil
		}
		s.reached = b.From
	}
	return nil, nil
}

func (s *search) lines(seg segment, data []byte, offset int64) (stoppedAt int64, stopped bool) {
	end := len(data)
	for end > 0 {
		begin := bytes.LastIndexByte(data[:end-1], '\n') + 1
		line := data[begin:end]
		end = begin
		if !containsAll(line, s.needles) {
			continue
		}
		var entry Entry
		if json.Unmarshal(line, &entry) != nil || !s.filter.matches(entry) {
			continue
		}
		s.reached = entry.Time
		if at := offset + int64(begin); !s.visit(entry, Cursor{seg, at}) {
			return at, true
		}
	}
	return 0, false
}
