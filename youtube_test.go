package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type route func(*http.Request) (*http.Response, error)

func (r route) RoundTrip(req *http.Request) (*http.Response, error) { return r(req) }
func mockTube(t *testing.T, h http.HandlerFunc) youtube {
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	dest, _ := url.Parse(server.URL)
	c := &http.Client{Transport: route(func(req *http.Request) (*http.Response, error) {
		cloned := req.Clone(req.Context())
		cloned.URL.Host = dest.Host
		cloned.URL.Scheme = dest.Scheme
		return http.DefaultTransport.RoundTrip(cloned)
	}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return youtube{c, func(time.Duration) {}}
}
func testPlan(t *testing.T) plan {
	v, e := inspect(sample, "")
	if e != nil {
		t.Fatal(e)
	}
	return plan{Platform: "youtube", Account: "test", Video: v, Meta: metadata{Title: "Example", Visibility: "private"}}
}
func initSession(w http.ResponseWriter) {
	w.Header().Set("Location", uploadAPI+"videos?upload_id=secret")
}
func success(w http.ResponseWriter) {
	fmt.Fprint(w, `{"id":"aBcd12345-_","status":{"privacyStatus":"private"}}`)
}
func TestResumeHTTP(t *testing.T) {
	p := testPlan(t)
	s := testDB(t)
	path := t.TempDir() + "/large.mp4"
	data := bytes.Repeat([]byte{42}, chunk+177)
	data[chunk] = 7
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	info, _ := os.Stat(path)
	p.Video.Path = path
	p.Video.Bytes = info.Size()
	p.Video.modified = info.ModTime()
	step := 0
	y := mockTube(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		part := r.Header.Get("Content-Range")
		step++
		switch step {
		case 1:
			if r.Method != "POST" || !bytes.Contains(b, []byte(`"privacyStatus":"private"`)) {
				t.Error("invalid initial request")
			}
			initSession(w)
		case 2:
			if len(b) != chunk || part != "bytes 0-8388607/8388785" {
				t.Error(part)
			}
			w.WriteHeader(503)
		case 3:
			if len(b) != 0 || part != "bytes */8388785" {
				t.Error("missing probe")
			}
			w.Header().Set("Range", "bytes=0-8388607")
			w.WriteHeader(308)
		case 4:
			if len(b) != 177 || b[0] != 7 || part != "bytes 8388608-8388784/8388785" {
				t.Error(part)
			}
			w.WriteHeader(500)
		case 5:
			if len(b) != 0 || part != "bytes */8388785" {
				t.Error("resent final bytes")
			}
			success(w)
		default:
			t.Error("unexpected request")
		}
	})
	if _, e := y.publish(s, account{Channel: "abc"}, p); e != nil {
		t.Fatal(e)
	}
	if step != 5 {
		t.Fatal(step)
	}
}
func TestFailedCaption(t *testing.T) {
	s := testDB(t)
	p := testPlan(t)
	p.Meta.Captions = t.TempDir() + "/en.srt"
	p.Meta.Language = "en"
	os.WriteFile(p.Meta.Captions, []byte("1\n00:00:00,000 --> 00:00:00,100\nHello"), 0600)
	y := mockTube(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "captions") {
			data, _ := io.ReadAll(r.Body)
			if !bytes.Contains(data, []byte("Hello")) || !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/related") {
				t.Error("incorrect multipart")
			}
			w.WriteHeader(403)
		} else if r.Method == "POST" {
			initSession(w)
		} else {
			success(w)
		}
	})
	a := account{Channel: "abc"}
	_, e := y.publish(s, a, p)
	checkCode(t, e, "SCOPE")
	a.Captions = 1
	_, e = y.publish(s, a, p)
	checkCode(t, e, "PARTIAL")
	_, e = y.publish(s, a, p)
	checkCode(t, e, "DUPLICATE")
}
func TestProtocolErrors(t *testing.T) {
	for _, code := range []string{"INTERRUPTED", "EXPIRED", "SESSION", "YOUTUBE"} {
		t.Run(code, func(t *testing.T) {
			s := testDB(t)
			tries := 0
			y := mockTube(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					initSession(w)
					return
				}
				tries++
				switch code {
				case "EXPIRED":
					w.WriteHeader(410)
				case "INTERRUPTED":
					w.WriteHeader(503)
				case "SESSION":
					w.Header().Set("Range", "bytes=0-99999999")
					w.WriteHeader(308)
				default:
					w.WriteHeader(403)
				}
			})
			_, e := y.publish(s, account{}, testPlan(t))
			checkCode(t, e, code)
			if code == "INTERRUPTED" && tries != 6 {
				t.Fatal(tries)
			}
		})
	}
	if validSession("https://example.com/upload/youtube/v3/videos") {
		t.Fatal("untrusted host")
	}
}
