package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/zalando/go-keyring"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const tikTokSample = "internal/media/testdata/tiktok.mp4"

func TestTikTokPreview(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	t.Setenv("CLI_UPLOADER_HOME", dir)
	args := []string{"upload", tikTokSample, "-p", "tiktok", "--dry-run"}
	raw := runJSON(t, 0, args...)
	if !strings.Contains(raw, `"visibility":"draft"`) || !strings.Contains(raw, `"sha256":`) {
		t.Fatal(raw)
	}
	for _, flags := range [][]string{{"--visibility", "public"}, {"--title", "x"}, {"--description", "text"}, {"--schedule", "tomorrow"}, {"--metadata", "examples/cartoon.json"}, {"--expect-sha256", "wrong"}, {"--share-to-feed"}, {"--tags", "office"}} {
		runJSON(t, 1, append(args, flags...)...)
	}
	runJSON(t, 1, "upload", reelSample, "-p", "tiktok", "--dry-run")
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("offline preview wrote state")
	}
}

func TestTikTokFlow(t *testing.T) {
	keyring.MockInit()
	s := testDB(t)
	path := filepath.Join(s.dir, "client.json")
	if e := os.WriteFile(path, []byte(`{"client_key":"key","client_secret":"secret-token"}`), 0600); e != nil {
		t.Fatal(e)
	}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var challenge, redirect string
	var refresh, uploads int
	status, uid := "SEND_TO_USER_INBOX", "owner"
	content, _ := os.ReadFile(tikTokSample)
	http.DefaultTransport = route(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || strings.Contains(r.URL.String(), "secret-token") {
			t.Fatal("unsafe URL")
		}
		if r.URL.Host == "open-upload.tiktokapis.com" {
			if r.Method != "PUT" || r.Header.Get("Authorization") != "" || r.Header.Get("Content-Type") != "video/mp4" || r.Header.Get("Content-Range") != fmt.Sprintf("bytes 0-%d/%d", len(content)-1, len(content)) {
				t.Fatal("invalid upload headers")
			}
			data, _ := io.ReadAll(r.Body)
			if !bytes.Equal(data, content) {
				t.Fatal("wrong upload")
			}
			uploads++
			return &http.Response{StatusCode: 201, Body: http.NoBody}, nil
		}
		if r.URL.Host != "open.tiktokapis.com" {
			t.Fatal("unexpected host")
		}
		if r.URL.Path == "/v2/oauth/token/" {
			if r.FormValue("client_key") != "key" || r.FormValue("client_secret") != "secret-token" {
				t.Fatal("wrong OAuth credentials")
			}
			expires := 30
			switch r.FormValue("grant_type") {
			case "authorization_code":
				if r.FormValue("code") != "a+b" || r.FormValue("redirect_uri") != redirect || fmt.Sprintf("%x", sha256.Sum256([]byte(r.FormValue("code_verifier")))) != challenge {
					t.Fatal("bad authorization exchange")
				}
			case "refresh_token":
				if r.FormValue("refresh_token") != "r0" {
					t.Fatal("wrong refresh")
				}
				refresh++
				expires = 7200
			default:
				t.Fatal("unexpected grant")
			}
			return graphReply(fmt.Sprintf(`{"access_token":"access%d","refresh_token":"r%d","open_id":"owner","scope":"video.upload,user.info.basic","expires_in":%d,"refresh_expires_in":15000}`, refresh, refresh, expires))
		}
		if r.Header.Get("Authorization") != fmt.Sprintf("Bearer access%d", refresh) {
			t.Fatal("bad token")
		}
		switch r.URL.Path {
		case "/v2/user/info/":
			return graphReply(fmt.Sprintf(`{"data":{"user":{"open_id":"%s","display_name":"Creator"}},"error":{"code":"ok"}}`, uid))
		case "/v2/post/publish/inbox/video/init/":
			var info struct {
				Source map[string]any `json:"source_info"`
			}
			if json.NewDecoder(r.Body).Decode(&info) != nil || info.Source["video_size"] != float64(len(content)) || info.Source["source"] != "FILE_UPLOAD" || info.Source["total_chunk_count"] != float64(1) || info.Source["chunk_size"] != float64(len(content)) {
				t.Fatal("invalid init")
			}
			return graphReply(`{"data":{"publish_id":"v_inbox_file~v2.123","upload_url":"https://open-upload.tiktokapis.com/video/?upload_token=private"},"error":{"code":"ok"}}`)
		case "/v2/post/publish/status/fetch/":
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"publish_id":"v_inbox_file~v2.123"}` {
				t.Fatal("wrong status request")
			}
			return graphReply(fmt.Sprintf(`{"data":{"status":"%s","publicaly_available_post_id":[7812378945678901234]},"error":{"code":"ok"}}`, status))
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	ac, e := s.loginTikTok("clips", path, func(address string) error {
		u, _ := url.Parse(address)
		q := u.Query()
		challenge, redirect = q.Get("code_challenge"), q.Get("redirect_uri")
		if u.Host != "www.tiktok.com" || q.Get("client_key") != "key" || q.Get("scope") != tikTokScopes || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || !strings.HasSuffix(redirect, "/callback/") || strings.Contains(address, "secret-token") {
			t.Fatal("unsafe OAuth parameters")
		}
		resp, e := (&http.Client{Transport: old, Timeout: 5 * time.Second}).Get(redirect + "?code=a%2Bb&state=" + q.Get("state"))
		if e == nil {
			resp.Body.Close()
		}
		return e
	})
	if e != nil || ac.Title != "Creator" || ac.Channel != "owner" {
		t.Fatal(e, ac)
	}
	runJSON(t, 0, "doctor", "-a", "clips", "--online")
	raw, _ := keyring.Get(ac.service(), ac.Name)
	var saved tikTokKey
	if json.Unmarshal([]byte(raw), &saved) != nil || saved.Refresh != "r1" {
		t.Fatal("rotation lost")
	}
	args := []string{"upload", tikTokSample, "-a", "clips", "-p", "tiktok"}
	if result := runJSON(t, 0, args...); !strings.Contains(result, `"published":false`) || !strings.Contains(result, `"publishId":"v_inbox_file~v2.123"`) {
		t.Fatal(result)
	}
	if dup := runJSON(t, 1, args...); !strings.Contains(dup, "DUPLICATE") || strings.Contains(dup, "youtu.be") {
		t.Fatal(dup)
	}
	if uploads != 1 || refresh != 1 {
		t.Fatal(uploads, refresh)
	}
	for _, state := range []string{"SEND_TO_USER_INBOX", "PUBLISH_COMPLETE", "FAILED"} {
		status = state
		reply := runJSON(t, 0, "status", "v_inbox_file~v2.123", "-a", "clips")
		if !strings.Contains(reply, state) || strings.Contains(reply, `"published":true`) != (state == "PUBLISH_COMPLETE") {
			t.Fatal(reply)
		}
	}
	if history := runJSON(t, 0, "history"); !strings.Contains(history, "pending") || strings.Contains(history, "upload_token") || !strings.Contains(history, "publishId") {
		t.Fatal(history)
	}
	if r := runJSON(t, 1, args...); !strings.Contains(r, "CONFLICT") {
		t.Fatal(r)
	}
	uid = "changed"
	runJSON(t, 1, "doctor", "-a", "clips", "--online")
	runJSON(t, 0, "accounts", "remove", "clips")
}

func TestTikTokChunkTransfer(t *testing.T) {
	s := testDB(t)
	path := filepath.Join(s.dir, "clip.mp4")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(23_000_007); e != nil {
		t.Fatal(e)
	}
	f.Close()
	st, _ := os.Stat(path)
	v := video{Path: path, Bytes: st.Size(), modified: st.ModTime(), SHA: "sample"}
	p := plan{Platform: "tiktok", Account: "clips", Video: v}
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	host := "example.org"
	calls := 0
	http.DefaultTransport = route(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "open.tiktokapis.com" {
			return graphReply(fmt.Sprintf(`{"data":{"publish_id":"id","upload_url":"https://%s/video/?upload_token=secret-token"},"error":{"code":"ok"}}`, host))
		}
		if r.URL.Host != "open-upload.tiktokapis.com" {
			t.Fatal("untrusted destination")
		}
		expected := []string{"bytes 0-9999999/23000007", "bytes 10000000-23000006/23000007"}
		if r.Header.Get("Content-Range") != expected[calls] {
			t.Fatal("incorrect range")
		}
		n, _ := io.Copy(io.Discard, r.Body)
		if n != r.ContentLength {
			t.Fatal(n)
		}
		calls++
		if calls == 2 {
			return nil, fmt.Errorf("secret-token")
		}
		return &http.Response{StatusCode: 206, Body: http.NoBody}, nil
	})
	tt := tikTok{"owner", "token"}
	_, e = tt.upload(s, p, io.Discard)
	checkCode(t, e, "TIKTOK")
	host = "open-upload.tiktokapis.com"
	_, e = tt.upload(s, p, io.Discard)
	checkCode(t, e, "CONFLICT")
	raw, _ := json.Marshal(e)
	if calls != 2 || strings.Contains(string(raw), "secret-token") || !strings.Contains(string(raw), "publishId") {
		t.Fatal(string(raw))
	}
	_, e = tt.upload(s, p, io.Discard)
	checkCode(t, e, "CONFLICT")
}
