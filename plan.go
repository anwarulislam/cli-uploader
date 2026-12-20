package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anwarulislam/cli-uploader/internal/media"
)

type problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func (p *problem) Error() string  { return p.Message }
func fail(code, msg string) error { return &problem{code, msg, nil} }

var (
	aliasRE    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
	languageRE = regexp.MustCompile(`^[a-z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)
	digits     = regexp.MustCompile(`^[0-9]+$`)
	cueRE      = regexp.MustCompile(`\d\d:\d\d[.,]\d{3}\s+-->\s+\d\d:\d\d`)
)

type metadata struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Category    string   `json:"category"`
	Visibility  string   `json:"visibility"`
	Schedule    string   `json:"schedule,omitempty"`
	Kids        *bool    `json:"madeForKids,omitempty"`
	Synthetic   *bool    `json:"syntheticMedia,omitempty"`
	Captions    string   `json:"captions,omitempty"`
	Language    string   `json:"language,omitempty"`
	ShareToFeed *bool    `json:"shareToFeed,omitempty"`
	Notify      bool     `json:"notifySubscribers"`
}
type video struct {
	media.Info
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	SHA      string `json:"sha256"`
	Mtime    int64  `json:"mtime"`
	modified time.Time
}
type plan struct {
	Platform string   `json:"platform"`
	Account  string   `json:"account"`
	Video    video    `json:"video"`
	Meta     metadata `json:"metadata"`
	DryRun   bool     `json:"dryRun"`
}

func readMeta(file, platform string) (metadata, error) {
	m := metadata{Visibility: "private", Category: "22", Tags: []string{}}
	if platform != "youtube" {
		m = metadata{}
	}
	if file == "" {
		return m, nil
	}
	raw, e := os.ReadFile(file)
	if e != nil {
		return m, e
	}
	var fields map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if json.Unmarshal(raw, &fields) != nil || fields == nil || dec.Decode(&m) != nil {
		return m, fail("INVALID_FILE", "Expected a JSON object with valid metadata fields")
	}
	for k, v := range fields {
		allowed := k == "title" || k == "description"
		switch platform {
		case "youtube":
			allowed = !strings.EqualFold(k, "shareToFeed")
		case "instagram":
			allowed = allowed || k == "visibility" || k == "shareToFeed"
		case "facebook":
			allowed = allowed || k == "visibility" || k == "schedule"
		}
		if !allowed {
			return m, fail("VALIDATION", "Unsupported metadata field for "+platform+": "+k)
		}
		if string(v) == "null" {
			return m, fail("VALIDATION", "Unexpected null in "+k)
		}
	}
	if m.Captions != "" && !filepath.IsAbs(m.Captions) {
		m.Captions = filepath.Join(filepath.Dir(file), m.Captions)
	}
	return m, nil
}

func (m *metadata) validate() error {
	m.Title = strings.TrimSpace(m.Title)
	if m.Title == "" || utf8.RuneCountInString(m.Title) > 100 || len(m.Description) > 5000 || strings.ContainsAny(m.Title+m.Description, "<>\x00") {
		return fail("VALIDATION", "Provide a title of 1–100 characters and at most 5000 description bytes. Remove angle brackets and nulls.")
	}
	if !digits.MatchString(m.Category) {
		return fail("VALIDATION", "Expected a numeric category ID")
	}
	n := len(m.Tags) - 1
	for i, t := range m.Tags {
		t = strings.TrimSpace(t)
		if t == "" {
			return fail("VALIDATION", "Empty tag")
		}
		m.Tags[i] = t
		n += utf8.RuneCountInString(t)
		if strings.Contains(t, " ") {
			n += 2
		}
	}
	if n > 500 {
		return fail("VALIDATION", "Tags exceed 500 characters")
	}
	switch m.Visibility {
	case "public", "private", "unlisted":
	default:
		return fail("VALIDATION", "Choose private, unlisted or public")
	}
	if m.Schedule != "" {
		when, e := time.Parse(time.RFC3339, m.Schedule)
		if e != nil || m.Visibility != "private" || !when.After(time.Now()) {
			return fail("SCHEDULE", "Use private visibility and a future RFC3339 timestamp with a timezone")
		}
		m.Schedule = when.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if m.Captions != "" || m.Language != "" {
		file, _, e := readCaptions(m.Captions, m.Language)
		if e != nil {
			return e
		}
		m.Captions = file
	}
	return nil
}
func readCaptions(path, lang string) (string, []byte, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if (ext != ".vtt" && ext != ".srt") || !languageRE.MatchString(lang) {
		return "", nil, fail("CAPTIONS", "Use an SRT or VTT file and --language, e.g. en")
	}
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", nil, e
	}
	f, e := os.Open(abs)
	if e != nil {
		return "", nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, 10000001))
	if e != nil || len(data) > 10000000 || !cueRE.Match(data) {
		return "", nil, fail("CAPTIONS", "Expected timed captions up to 10 MB")
	}
	return abs, data, nil
}
func (v video) unchanged() error {
	s, e := os.Stat(v.Path)
	if e != nil || s.Size() != v.Bytes || !s.ModTime().Equal(v.modified) {
		return fail("CHANGED", "File changed since inspection. Check the render.")
	}
	return nil
}
func inspect(name, expected string) (video, error) {
	var v video
	path, e := filepath.Abs(name)
	if e != nil {
		return v, e
	}
	v.Path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return v, e
	}
	s, e := os.Stat(v.Path)
	if e != nil || !s.Mode().IsRegular() || s.Size() == 0 || s.Size() > 256<<30 {
		return v, fail("VIDEO", "Expected a nonempty regular video file up to 256 GiB")
	}
	v.Bytes = s.Size()
	v.modified = s.ModTime()
	v.Mtime = v.modified.UnixMilli()
	f, e := os.Open(v.Path)
	if e != nil {
		return v, e
	}
	defer f.Close()
	v.Info, e = media.Probe(f)
	if e != nil {
		return v, fail("VIDEO", e.Error())
	}
	hash := sha256.New()
	if _, e = io.Copy(hash, io.NewSectionReader(f, 0, v.Bytes)); e != nil {
		return v, e
	}
	v.SHA = fmt.Sprintf("%x", hash.Sum(nil))
	if expected != "" && expected != v.SHA {
		return v, fail("CHANGED", "Video differs from the approved SHA-256")
	}
	return v, v.unchanged()
}
