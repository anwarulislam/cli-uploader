package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const sample = "internal/media/testdata/test.mp4"

func testDB(t *testing.T) *store {
	t.Helper()
	t.Setenv("CLI_UPLOADER_HOME", t.TempDir())
	s, e := openStore()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func checkCode(t *testing.T, e error, c string) {
	t.Helper()
	var p *problem
	if !errors.As(e, &p) || p.Code != c {
		t.Fatalf("want %s, got %v", c, e)
	}
}
func TestMeta(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "meta.json")
	os.WriteFile(filepath.Join(dir, "en.srt"), []byte("1\n00:00:00,000 --> 00:00:00,100\nHi"), 0600)
	os.WriteFile(file, []byte(`{"title":"Hello","language":"en","captions":"en.srt","schedule":"2099-01-01T20:00:00+06:00"}`), 0600)
	m, e := readMeta(file, "youtube")
	if e != nil || m.validate() != nil || m.Visibility != "private" || m.Schedule != "2099-01-01T14:00:00.000Z" {
		t.Fatal(m, e)
	}
	m.Visibility = "public"
	checkCode(t, m.validate(), "SCHEDULE")
	m.Visibility = "private"
	m.Schedule = "2020-01-01T00:00:00Z"
	checkCode(t, m.validate(), "SCHEDULE")
	os.WriteFile(file, []byte(`{"titel":"typo"}`), 0600)
	_, e = readMeta(file, "youtube")
	checkCode(t, e, "INVALID_FILE")
}
func TestFingerprint(t *testing.T) {
	_, e := inspect(sample, "mismatch")
	checkCode(t, e, "CHANGED")
}
func TestLockAndResume(t *testing.T) {
	s := testDB(t)
	p := plan{Platform: "youtube", Video: video{SHA: "abc"}, Meta: metadata{Title: "t"}}
	j, e := s.acquire(p, "foo")
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.acquire(p, "foo")
	checkCode(t, e, "BUSY")
	checkCode(t, s.clear(j.key), "BUSY")
	if e = j.save("mock"); e != nil {
		t.Fatal(e)
	}
	j.lock.Close()
	p.Meta.Title = "other"
	_, e = s.acquire(p, "foo")
	checkCode(t, e, "CONFLICT")
	p.Meta.Title = "t"
	j, e = s.acquire(p, "foo")
	if e != nil || j.session != "mock" {
		t.Fatal(e)
	}
	if e = j.complete("vid"); e != nil {
		t.Fatal(e)
	}
	j.lock.Close()
	_, e = s.acquire(p, "foo")
	checkCode(t, e, "DUPLICATE")
	checkCode(t, s.clear(j.key), "NOT_PENDING")
}
