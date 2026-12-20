package main

import (
	"bytes"
	"encoding/json"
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

const reelSample = "internal/media/testdata/reel.mp4"

func TestReelPreview(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "absent")
	t.Setenv("CLI_UPLOADER_HOME", state)
	path := filepath.Join(dir, "post.json")
	if e := os.WriteFile(path, []byte(`{"title":"Heading","description":"Text","shareToFeed":false}`), 0600); e != nil {
		t.Fatal(e)
	}
	args := []string{"upload", reelSample, "-p", "instagram", "--metadata", path, "--description", "My café #reel", "--share-to-feed"}
	var reply struct {
		Data struct {
			Video    video
			Metadata struct {
				Caption, Visibility string
				ShareToFeed         bool
			}
		}
	}
	raw := runJSON(t, 0, append(args, "--dry-run")...)
	if json.Unmarshal([]byte(raw), &reply) != nil || reply.Data.Metadata.Caption != "Heading\n\nMy café #reel" || !reply.Data.Metadata.ShareToFeed || reply.Data.Metadata.Visibility != "public" || reply.Data.Video.SHA == "" {
		t.Fatal(raw)
	}
	runJSON(t, 1, args...)
	for _, flags := range [][]string{{"--schedule", "2099-01-01T00:00:00Z"}, {"--visibility", "draft"}, {"--tags", "a"}, {"--description", strings.Repeat("é", 2201)}, {"--expect-sha256", "wrong"}} {
		runJSON(t, 1, append(append([]string{"--dry-run"}, args...), flags...)...)
	}
	runJSON(t, 1, "upload", sample, "-p", "instagram", "--dry-run")
	runJSON(t, 1, "upload", reelSample, "-p", "youtube", "--metadata", path, "--dry-run")
	runJSON(t, 1, "upload", reelSample, "-p", "facebook", "-t", "title", "--share-to-feed", "--dry-run")
	if _, e := os.Stat(state); !os.IsNotExist(e) {
		t.Fatal("preview or invalid command wrote account state")
	}
}

func graphReply(body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestInstagramCommands(t *testing.T) {
	keyring.MockInit()
	s := testDB(t)
	path := filepath.Join(s.dir, "token")
	if e := os.WriteFile(path, []byte("secret-token\n"), 0600); e != nil {
		t.Fatal(e)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	linked := "456"
	publishCount := 0
	file, _ := os.ReadFile(reelSample)
	http.DefaultTransport = route(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || strings.Contains(r.URL.String(), "secret-token") {
			t.Fatal("unsafe request")
		}
		if r.URL.Host == "rupload.facebook.com" {
			if r.Method != "POST" || r.Header.Get("Authorization") != "OAuth secret-token" || r.Header.Get("offset") != "0" || r.Header.Get("file_size") != strconv.Itoa(len(file)) || r.ContentLength != int64(len(file)) {
				t.Fatal("invalid upload headers")
			}
			data, e := io.ReadAll(r.Body)
			r.Body.Close()
			if e != nil || !bytes.Equal(data, file) {
				t.Fatal("different video")
			}
			return graphReply(`{"success":true}`)
		}
		if r.URL.Host != "graph.facebook.com" || r.Header.Get("Authorization") != "Bearer secret-token" {
			t.Fatal("unexpected destination or token")
		}
		switch r.URL.Path {
		case "/v27.0/me":
			return graphReply(`{"id":"123","name":"Town","category":"Community"}`)
		case "/v27.0/123":
			if !strings.Contains(r.URL.Query().Get("fields"), "instagram_business_account") {
				t.Fatal("missing linked account")
			}
			return graphReply(fmt.Sprintf(`{"id":"123","instagram_business_account":{"id":"%s","username":"studio"}}`, linked))
		case "/v27.0/456/media":
			if r.Method != "POST" || r.FormValue("share_to_feed") != "false" || r.FormValue("media_type") != "REELS" || r.FormValue("caption") != "This & that #fun" || r.FormValue("upload_type") != "resumable" {
				t.Fatal("wrong reel metadata")
			}
			return graphReply(`{"id":"789","uri":"https://rupload.facebook.com/ig-api-upload/v27.0/789"}`)
		case "/v27.0/789":
			return graphReply(`{"id":"789","status_code":"FINISHED"}`)
		case "/v27.0/456/media_publish":
			if r.Method != "POST" || r.FormValue("creation_id") != "789" {
				t.Fatal("wrong publish request")
			}
			publishCount++
			return graphReply(`{"id":"999"}`)
		case "/v27.0/999":
			return graphReply(`{"id":"999","owner":{"id":"456"},"permalink":"https://www.instagram.com/reel/abc/"}`)
		case "/v27.0/000":
			return graphReply(`{"error":{"code":190,"message":"secret-token"}}`)
		default:
			t.Fatal(r.URL.Path)
		}
		return nil, nil
	})
	runJSON(t, 0, "auth", "facebook", "-a", "page", "--page-id", "123", "--token-file", path)
	runJSON(t, 0, "auth", "instagram", "-a", "reels", "--facebook-account", "page")
	runJSON(t, 0, "auth", "instagram", "-a", "reels", "--page-id", "123", "--token-file", path)
	runJSON(t, 1, "auth", "instagram", "-a", "page", "--facebook-account", "page")
	runJSON(t, 0, "accounts", "remove", "page")
	if raw := runJSON(t, 0, "doctor", "-a", "reels", "--online"); !strings.Contains(raw, "@studio") {
		t.Fatal(raw)
	}
	args := []string{"upload", reelSample, "-a", "reels", "-p", "instagram", "--visibility", "public", "--description", "This & that #fun"}
	if raw := runJSON(t, 0, args...); !strings.Contains(raw, "instagram.com/reel/abc") || !strings.Contains(raw, `"videoId":"999"`) {
		t.Fatal(raw)
	}
	if raw := runJSON(t, 1, args...); !strings.Contains(raw, "DUPLICATE") || strings.Contains(raw, "youtu.be") {
		t.Fatal(raw)
	}
	runJSON(t, 0, "status", "999", "-a", "reels")
	runJSON(t, 0, "status", "789", "-a", "reels", "--container")
	runJSON(t, 1, "status", "000", "-a", "reels")
	runJSON(t, 0, "history")
	linked = "111"
	runJSON(t, 1, "doctor", "-a", "reels", "--online")
	runJSON(t, 1, args...)
	if publishCount != 1 {
		t.Fatal(publishCount)
	}
	runJSON(t, 0, "accounts", "remove", "reels")
	if _, e := keyring.Get("cli-uploader.instagram", "reels"); e == nil {
		t.Fatal("retained key")
	}
}

func TestInstagramRecovery(t *testing.T) {
	for _, mode := range []string{"interrupted", "ambiguous", "bad_host", "expired", "error", "published"} {
		t.Run(mode, func(t *testing.T) {
			s := testDB(t)
			v, e := inspect(reelSample, "")
			if e != nil {
				t.Fatal(e)
			}
			p := plan{Account: "studio", Platform: "instagram", Meta: metadata{Visibility: "public", ShareToFeed: new(bool)}, Video: v}
			ig := instagram{id: "456", token: "secret-token", client: &http.Client{}, sleep: func(time.Duration) {}}
			starts, uploads, polls, posts := 0, 0, 0, 0
			ig.client.Transport = route(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/v27.0/456/media":
					starts++
					if mode == "bad_host" {
						return graphReply(`{"id":"789","uri":"https://rupload.facebook.com.example.org/ig-api-upload/v27.0/789"}`)
					}
					return graphReply(`{"id":"789","uri":"https://rupload.facebook.com/ig-api-upload/v27.0/789"}`)
				case "/ig-api-upload/v27.0/789":
					r.Body.Close()
					uploads++
					return graphReply(`{"success":true}`)
				case "/v27.0/789":
					polls++
					code := strings.ToUpper(mode)
					if mode == "interrupted" && polls <= 6 {
						code = "IN_PROGRESS"
					} else if mode == "interrupted" || mode == "ambiguous" {
						code = "FINISHED"
					}
					return graphReply(fmt.Sprintf(`{"id":"789","status_code":"%s"}`, code))
				case "/v27.0/456/media_publish":
					posts++
					if mode == "ambiguous" {
						return nil, io.ErrUnexpectedEOF
					}
					return graphReply(`{"id":"999"}`)
				case "/v27.0/999":
					return nil, io.ErrUnexpectedEOF
				default:
					t.Fatal(r.URL.Path)
				}
				return nil, nil
			})
			_, e = ig.publish(s, p)
			switch mode {
			case "bad_host":
				checkCode(t, e, "SESSION")
				if uploads != 0 {
					t.Fatal("sent to untrusted host")
				}
			case "ambiguous":
				checkCode(t, e, "CONFLICT")
				_, e = ig.publish(s, p)
				checkCode(t, e, "CONFLICT")
				if posts != 1 {
					t.Fatal("replayed publication")
				}
			case "interrupted":
				checkCode(t, e, "INTERRUPTED")
				out, e := ig.publish(s, p)
				if e != nil || out["videoId"] != "999" || starts != 1 || uploads != 1 || posts != 1 {
					t.Fatal(out, e, starts, uploads, posts)
				}
			case "published":
				checkCode(t, e, "CONFLICT")
			default:
				checkCode(t, e, strings.ToUpper(mode))
			}
			if mode != "ambiguous" && mode != "interrupted" && posts != 0 {
				t.Fatal("published unready container")
			}
		})
	}
}
