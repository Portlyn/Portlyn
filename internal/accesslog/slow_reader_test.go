package accesslog

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// slowExport starts an export whose reader does not take the first row.
func slowExport(t *testing.T, rec *Recorder) {
	t.Helper()
	reading, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_ = rec.Each(context.Background(), Filter{}, func(Entry) bool {
			close(reading)
			<-release
			return false
		})
	}()
	<-reading
	t.Cleanup(func() { close(release); <-done })
}

func within(t *testing.T, what string, work func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); work() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal(what)
	}
}

func TestASlowExportHoldsNobodyUp(t *testing.T) {
	for name, dir := range map[string]string{"files": t.TempDir(), "memory": ""} {
		t.Run(name, func(t *testing.T) {
			rec, err := New(Options{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer rec.Close()
			rec.Record(Entry{Time: time.Now(), Path: "/a"})
			within(t, "the request was not stored", func() {
				for len(rec.List(Filter{}, 10)) == 0 {
					time.Sleep(time.Millisecond)
				}
			})
			slowExport(t, rec)
			slowExport(t, rec)
			within(t, "a request waits for the export", func() { rec.Record(Entry{Time: time.Now(), Path: "/b"}) })
			within(t, "the dashboard waits for the export", func() { rec.List(Filter{}, 10) })
		})
	}
}

func TestAFailedCompressionLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	rec := newFiles(t, dir)
	write(t, rec, numbered(0, 3, day, time.Second)...)
	blocked := filepath.Join(dir, "2026-12-30.log.gz")
	if err := os.MkdirAll(filepath.Join(blocked, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := pack(dir, segment{day: "2026-12-30"}); err == nil {
		t.Fatal("the target cannot be replaced")
	}
	if _, err := os.Stat(blocked + ".part"); !os.IsNotExist(err) {
		t.Fatal("half a file takes up space")
	}
}
