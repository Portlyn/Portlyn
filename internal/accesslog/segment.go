package accesslog

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	plainSuffix  = ".log"
	packedSuffix = ".log.gz"
	indexSuffix  = ".idx"
)

// segment is the log of a day. A very busy day has several parts.
type segment struct {
	day  string
	part int
}

func (s segment) compare(other segment) int {
	return cmp.Or(cmp.Compare(s.day, other.day), cmp.Compare(s.part, other.part))
}

func (s segment) name() string {
	if s.part == 0 {
		return s.day
	}
	return s.day + "-" + strconv.Itoa(s.part+1)
}

var segmentFile = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:-(\d{1,6}))?\.(log|log\.gz|idx)$`)

func parseSegment(file string) (segment, bool) {
	match := segmentFile.FindStringSubmatch(file)
	if match == nil {
		return segment{}, false
	}
	out := segment{day: match[1]}
	if match[2] != "" {
		number, _ := strconv.Atoi(match[2])
		if number < 2 {
			return segment{}, false
		}
		out.part = number - 1
	}
	return out, true
}

// stored is what the folder holds of a segment.
type stored struct {
	segment
	plain, packed bool
	bytes         int64
}

func listSegments(dir string) ([]stored, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	found := map[segment]stored{}
	for _, file := range files {
		seg, ok := parseSegment(file.Name())
		if !ok {
			continue
		}
		item := found[seg]
		item.segment = seg
		if info, err := file.Info(); err == nil {
			item.bytes += info.Size()
		}
		item.plain = item.plain || strings.HasSuffix(file.Name(), plainSuffix)
		item.packed = item.packed || strings.HasSuffix(file.Name(), packedSuffix)
		found[seg] = item
	}
	out := make([]stored, 0, len(found))
	for _, item := range found {
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b stored) int { return a.compare(b.segment) })
	return out, nil
}

var errNoIndex = errors.New("the index does not fit the file")

// readIndex returns the blocks of a segment, and whether they are in a packed
// file.
func readIndex(dir string, seg segment) (blocks []block, packed bool, err error) {
	raw, err := os.ReadFile(filepath.Join(dir, seg.name()+indexSuffix))
	if err != nil {
		return nil, false, err
	}
	var at, packedAt int64
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		var next block
		if err := decoder.Decode(&next); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return blocks, packed, errNoIndex
		}
		if next.At != at || next.Len <= 0 || next.PackedAt != packedAt || len(blocks) > 0 && packed != (next.Packed > 0) {
			return blocks, packed, errNoIndex
		}
		packed = next.Packed > 0
		at, packedAt = at+next.Len, packedAt+next.Packed
		blocks = append(blocks, next)
	}
	return blocks, packed, nil
}

func endOf(blocks []block) int64 {
	if len(blocks) == 0 {
		return 0
	}
	last := blocks[len(blocks)-1]
	return last.At + last.Len
}

// scanBlocks finds out what a plain file holds from a position on. A line that
// a crash cut off does not count.
func scanBlocks(file io.ReadSeeker, from int64) ([]block, error) {
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return nil, err
	}
	var (
		blocks  []block
		current *block
		reader  = bufio.NewReaderSize(file, 256<<10)
	)
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		var entry Entry
		if json.Unmarshal(line, &entry) != nil && current != nil {
			current.Len += int64(len(line))
			continue
		}
		if current == nil || current.startsNew(entry.Time) {
			if current != nil {
				current.shorten()
				blocks, from = append(blocks, *current), current.At+current.Len
			}
			current = newBlock(from)
		}
		current.add(entry, int64(len(line)))
	}
	if current != nil {
		blocks = append(blocks, *current)
	}
	return blocks, nil
}

func writeIndex(dir string, seg segment, blocks []block) error {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	for i := range blocks {
		if err := encoder.Encode(&blocks[i]); err != nil {
			return err
		}
	}
	path := filepath.Join(dir, seg.name()+indexSuffix)
	defer os.Remove(path + ".part")
	if err := os.WriteFile(path+".part", out.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".part", path)
}

// pack compresses a finished segment. Every block is a gzip member of its own,
// so the dashboard can read one of them, and zcat still reads the whole file.
func pack(dir string, seg segment) error {
	path := filepath.Join(dir, seg.name())
	source, err := os.Open(path + plainSuffix)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	blocks, packed, err := readIndex(dir, seg)
	if err != nil || packed || endOf(blocks) != info.Size() {
		if blocks, err = scanBlocks(source, 0); err != nil {
			return err
		}
	}
	if len(blocks) == 0 {
		return removeSegment(dir, seg)
	}

	target, err := os.OpenFile(path+packedSuffix+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(path + packedSuffix + ".part")
	defer target.Close()
	counted := &countingWriter{to: target}
	for i := range blocks {
		blocks[i].PackedAt = counted.written
		member := gzip.NewWriter(counted)
		if _, err := io.Copy(member, io.NewSectionReader(source, blocks[i].At, blocks[i].Len)); err != nil {
			return err
		}
		if err := member.Close(); err != nil {
			return err
		}
		blocks[i].Packed = counted.written - blocks[i].PackedAt
	}
	if err := errors.Join(target.Sync(), target.Close()); err != nil {
		return err
	}
	if err := os.Rename(path+packedSuffix+".part", path+packedSuffix); err != nil {
		return err
	}
	if err := writeIndex(dir, seg, blocks); err != nil {
		return err
	}
	return os.Remove(path + plainSuffix)
}

// unpack brings a packed file without a usable index back to where pack begins.
// Of a damaged file it saves what comes before the damage.
func unpack(dir string, seg segment) error {
	path := filepath.Join(dir, seg.name())
	source, err := os.Open(path + packedSuffix)
	if err != nil {
		return err
	}
	defer source.Close()
	reader, err := gzip.NewReader(source)
	if err != nil {
		return removeSegment(dir, seg)
	}
	target, err := os.OpenFile(path+plainSuffix+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(path + plainSuffix + ".part")
	defer target.Close()
	buffer := make([]byte, 64<<10)
	for {
		n, readErr := reader.Read(buffer)
		if _, err := target.Write(buffer[:n]); err != nil {
			return err
		}
		if readErr != nil {
			break
		}
	}
	if err := target.Close(); err != nil {
		return err
	}
	return os.Rename(path+plainSuffix+".part", path+plainSuffix)
}

func removeSegment(dir string, seg segment) error {
	var problems []error
	for _, suffix := range []string{plainSuffix, packedSuffix, indexSuffix} {
		if err := os.Remove(filepath.Join(dir, seg.name()+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

type countingWriter struct {
	to      io.Writer
	written int64
}

func (w *countingWriter) Write(data []byte) (int, error) {
	n, err := w.to.Write(data)
	w.written += int64(n)
	return n, err
}

func dayOf(at time.Time) string {
	return at.UTC().Format(time.DateOnly)
}

// Cursor is a place between two requests. It stays valid when the file is
// compressed.
type Cursor struct {
	segment
	at int64
}

func (c Cursor) String() string {
	return fmt.Sprintf("%s.%d.%d", c.day, c.part, c.at)
}

func ParseCursor(raw string) (Cursor, bool) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[0] == "" {
		return Cursor{}, false
	}
	part, partErr := strconv.Atoi(parts[1])
	at, atErr := strconv.ParseInt(parts[2], 10, 64)
	if partErr != nil || atErr != nil || part < 0 || at < 0 {
		return Cursor{}, false
	}
	return Cursor{segment{parts[0], part}, at}, true
}

func (c Cursor) compare(other Cursor) int {
	return cmp.Or(c.segment.compare(other.segment), cmp.Compare(c.at, other.at))
}
