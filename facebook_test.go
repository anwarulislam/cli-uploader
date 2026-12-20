package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

func runJSON(t *testing.T, code int, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	got := execute(append(args, "--json"), &buf, &buf)
	if got != code || !json.Valid(buf.Bytes()) || strings.Contains(buf.String(), "secret-token") {
		t.Fatalf("%v: %d %s", args, got, buf.String())
	}
	return buf.String()
}

func TestFacebookOffline(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "absent")
	t.Setenv("CLI_UPLOADER_HOME", state)
	meta := filepath.Join(dir, "meta.json")
	if e := os.WriteFile(meta, []byte(`{"title":"Old","description":"hello"}`), 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"upload", sample, "-p", "facebook", "--dry-run", "--metadata", meta, "--title", "New"}
	raw := runJSON(t, 0, args...)
	if !strings.Contains(raw, `"visibility":"draft"`) || !strings.Contains(raw, `"title":"New"`) || strings.Contains(raw, "category") {
		t.Fatal(raw)
	}
	for _, bad := range [][]string{{"--visibility", "private"}, {"--schedule", "2000-01-01T00:00:00Z"}, {"--schedule", time.Now().AddDate(0, 7, 0).Format(time.RFC3339)}, {"--notify-subscribers", "false"}, {"--language", "en"}, {"--expect-sha256", "oops"}} {
		runJSON(t, 1, append(args, bad...)...)
	}
	args[3] = "facebook-profile"
	raw = runJSON(t, 0, args...)
	if !strings.Contains(raw, `"postText":"New\n\nhello"`) || !strings.Contains(raw, `"uploaded":false`) {
		t.Fatal(raw)
	}
	var plain bytes.Buffer
	if execute(args, &plain, &plain) != 0 || !strings.Contains(plain.String(), "New\n\nhello") || !strings.Contains(plain.String(), "No video uploaded") {
		t.Fatal(plain.String())
	}
	runJSON(t, 1, append(args, "--account", "page")...)
	runJSON(t, 1, append(args, "--visibility", "public")...)
	if e := os.WriteFile(meta, []byte(`{"title":"Test","tags":[]}`), 0600); e != nil {
		t.Fatal(e)
	}
	runJSON(t, 1, args...)
	args[3] = "facebook"
	runJSON(t, 1, args...)
	if _, e := os.Stat(state); !os.IsNotExist(e) {
		t.Fatal("offline preview wrote state")
	}
	var dest string
	post, e := profilePost(plan{Meta: metadata{Title: "private title"}}, func(url string) error { dest = url; return nil })
	if e != nil || dest != "https://www.facebook.com/me/" || post.Uploaded || !post.ManualActionRequired {
		t.Fatal(post, e, dest)
	}
}

func TestAccountMigration(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("CLI_UPLOADER_HOME", dir)
	old, e := sql.Open("sqlite", filepath.Join(dir, "state.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	_, e = old.Exec("CREATE TABLE accounts(name TEXT PRIMARY KEY,channelId TEXT,title TEXT,captions INTEGER); INSERT INTO accounts VALUES('channel','123','My channel',1)")
	old.Close()
	if e != nil {
		t.Fatal(e)
	}
	s, e := openStore()
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ch, e := s.get("channel")
	if e != nil || ch.Platform != "youtube" || ch.Captions != 1 || ch.Channel != "123" {
		t.Fatal(ch, e)
	}
	_, e = s.saveAccount(account{Name: "channel", Channel: "123", Platform: "facebook"}, "bad")
	checkCode(t, e, "ACCOUNT")
	_, e = connectFacebook(ch)
	checkCode(t, e, "ACCOUNT")
}

func TestFacebookCommands(t *testing.T) {
	keyring.MockInit()
	s := testDB(t)
	file := filepath.Join(s.dir, "token")
	if e := os.WriteFile(file, []byte("\uFEFFsecret-token\r\n"), 0600); e != nil {
		t.Fatal(e)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	page := "123"
	http.DefaultTransport = route(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "Bearer secret-token" || strings.Contains(req.URL.String(), "secret-token") || req.URL.Host != "graph.facebook.com" {
			t.Fatal("invalid authorization")
		}
		var data string
		switch req.URL.Path {
		case "/v27.0/me":
			data = fmt.Sprintf(`{"id":"%s","name":"Town","category":"Community"}`, page)
		case "/v27.0/456":
			data = `{"id":"456","from":{"id":"123"},"status":{"video_status":"ready"},"published":false}`
		case "/v27.0/789":
			data = `{"id":"789","from":{"id":"999"}}`
		case "/v27.0/888":
			data = `{"error":{"message":"secret-token","code":190}}`
		default:
			t.Fatal(req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	auth := []string{"auth", "facebook", "--account", "town", "--page-id", "123", "--token-file", file}
	runJSON(t, 0, auth...)
	if raw := runJSON(t, 0, "accounts", "list"); !strings.Contains(raw, `"platform":"facebook"`) {
		t.Fatal(raw)
	}
	runJSON(t, 0, "doctor", "--online", "-a", "town")
	if raw := runJSON(t, 0, "status", "456", "-a", "town"); !strings.Contains(raw, `"published":false`) || !strings.Contains(raw, `"processing":"ready"`) {
		t.Fatal(raw)
	}
	runJSON(t, 1, "status", "789", "-a", "town")
	if raw := runJSON(t, 1, "status", "888", "-a", "town"); !strings.Contains(raw, `"code":"AUTH"`) {
		t.Fatal(raw)
	}
	runJSON(t, 1, "upload", sample, "-a", "town", "--title", "test")
	page = "999"
	runJSON(t, 1, auth...)
	runJSON(t, 1, "doctor", "--online", "-a", "town")
	runJSON(t, 1, "upload", sample, "-a", "town", "--title", "test", "-p", "facebook")
	runJSON(t, 0, "accounts", "remove", "town")
	if _, e := keyring.Get("cli-uploader.facebook", "town"); !errors.Is(e, keyring.ErrNotFound) {
		t.Fatal("retained Page token")
	}
}

func TestFacebookUpload(t *testing.T) {
	for _, mode := range []string{"draft", "public", "scheduled", "ambiguous", "bad_range"} {
		t.Run(mode, func(t *testing.T) {
			s := testDB(t)
			p := testPlan(t)
			p.Platform = "facebook"
			p.Meta = metadata{Title: "Test", Description: "A & B"}
			when := time.Now().Add(24 * time.Hour)
			if mode == "scheduled" {
				p.Meta.Schedule = when.Format(time.RFC3339)
			}
			if mode == "public" {
				p.Meta.Visibility = mode
			}
			if e := p.Meta.validateFacebook(p.Platform); e != nil {
				t.Fatal(e)
			}
			data, e := os.ReadFile(sample)
			if e != nil {
				t.Fatal(e)
			}
			size := strconv.Itoa(len(data))
			steps := 0
			fb := newFacebook("123", "secret-token")
			fb.client.Transport = route(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != graphAPI+"123/videos" || r.Method != "POST" || r.ContentLength <= 0 || r.Header.Get("Authorization") != "Bearer secret-token" {
					t.Fatal("wrong destination")
				}
				if e := r.ParseMultipartForm(1 << 20); e != nil {
					t.Fatal(e)
				}
				steps++
				phase := r.FormValue("upload_phase")
				var reply string
				if steps > 1 && r.FormValue("upload_session_id") != "321" {
					t.Fatal("session")
				}
				switch steps {
				case 1:
					if phase != "start" || r.FormValue("file_size") != size {
						t.Fatal("start")
					}
					reply = `{"upload_session_id":"321","video_id":"456","start_offset":"0","end_offset":"10"}`
				case 2, 3, 4:
					start := 0
					end := 10
					if steps > 2 {
						start = 10
						end = len(data)
					}
					if phase != "transfer" || r.FormValue("start_offset") != strconv.Itoa(start) {
						t.Fatal("offset")
					}
					part, _, e := r.FormFile("video_file_chunk")
					if e != nil {
						t.Fatal(e)
					}
					body, e := io.ReadAll(part)
					part.Close()
					if e != nil || !bytes.Equal(body, data[start:end]) {
						t.Fatal("chunk data")
					}
					if steps == 3 {
						return nil, io.ErrUnexpectedEOF
					}
					reply = fmt.Sprintf(`{"start_offset":"%d","end_offset":"%s"}`, end, size)
					if mode == "bad_range" {
						reply = `{"start_offset":"10","end_offset":"999999"}`
					}
				case 5:
					if phase != "finish" || r.FormValue("title") != "Test" || r.FormValue("description") != "A & B" || r.FormValue("published") != strconv.FormatBool(mode == "public") {
						t.Fatal(r.Form)
					}
					if mode == "draft" && r.FormValue("unpublished_content_type") != "DRAFT" {
						t.Fatal(r.Form)
					}
					if mode == "scheduled" && (r.FormValue("scheduled_publish_time") != strconv.FormatInt(when.Unix(), 10) || r.FormValue("unpublished_content_type") != "SCHEDULED") {
						t.Fatal(r.Form)
					}
					if mode == "ambiguous" {
						return nil, io.ErrUnexpectedEOF
					}
					reply = `{"success":true}`
				default:
					t.Fatal("repeated write")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})
			_, e = fb.publish(s, p)
			if mode == "bad_range" {
				checkCode(t, e, "SESSION")
				return
			}
			checkCode(t, e, "INTERRUPTED")
			out, e := fb.publish(s, p)
			if mode == "ambiguous" {
				checkCode(t, e, "CONFLICT")
				_, e = fb.publish(s, p)
				checkCode(t, e, "CONFLICT")
				return
			}
			if e != nil || out.ID != "456" || out.Visibility != mode || steps != 5 {
				t.Fatal(out, e)
			}
			_, e = fb.publish(s, p)
			checkCode(t, e, "DUPLICATE")
			if e.(*problem).Details.(map[string]string)["url"] != facebookURL("456") {
				t.Fatal(e)
			}
			hist, e := s.history()
			if e != nil || len(hist) != 1 || hist[0]["platform"] != "facebook" || hist[0]["state"] != "uploaded" {
				t.Fatal(hist, e)
			}
		})
	}
}
