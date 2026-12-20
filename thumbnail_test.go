package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestThumbnailPreview(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "unused")
	t.Setenv("CLI_UPLOADER_HOME", state)
	file := filepath.Join(dir, "cover.dat")
	for _, kind := range []string{"png", "jpeg"} {
		var b bytes.Buffer
		pixels := image.NewRGBA(image.Rect(0, 0, 9, 16))
		var err error
		if kind == "png" {
			err = png.Encode(&b, pixels)
		} else {
			err = jpeg.Encode(&b, pixels, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		args := []string{"thumbnail", "aBcd12345-_", file, "--dry-run", "--json"}
		var reply struct {
			Data struct {
				Image  cover
				DryRun bool
			}
		}
		if execute(args, &buf, &buf) != 0 || json.Unmarshal(buf.Bytes(), &reply) != nil {
			t.Fatal(buf.String())
		}
		img := reply.Data.Image
		if !reply.Data.DryRun || img.MIME != "image/"+kind || img.Width != 9 || img.Height != 16 || img.Bytes != b.Len() || len(img.SHA) != 64 {
			t.Fatal(buf.String())
		}
		if execute(append(args, "--expect-sha256", "bad"), io.Discard, io.Discard) == 0 {
			t.Fatal("accepted wrong hash")
		}
	}
	if _, err := readCover(sample, ""); err == nil {
		t.Fatal("accepted video as cover")
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatal("preview accessed state")
	}
}

func TestThumbnailAPI(t *testing.T) {
	const id = "aBcd12345-_"
	img := &cover{MIME: "image/png", data: []byte("image payload")}
	for _, tc := range []struct {
		name, channel, processing string
		image                     *cover
		post, ok                  bool
	}{
		{"read", "owner", "succeeded", nil, false, true},
		{"another channel", "other", "succeeded", img, false, false},
		{"processing", "owner", "processing", img, false, false},
		{"upload", "owner", "succeeded", img, true, true},
		{"denied", "owner", "succeeded", img, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posted := make(chan bool, 2)
			y := mockTube(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case "GET":
					if r.URL.Query().Get("id") != id {
						t.Error(r.URL)
					}
					fmt.Fprintf(w, `{"items":[{"id":%q,"snippet":{"channelId":%q,"thumbnails":{"high":{"url":"old"}}},"processingDetails":{"processingStatus":%q}}]}`, id, tc.channel, tc.processing)
				case "POST":
					posted <- true
					data, _ := io.ReadAll(r.Body)
					if r.URL.Path != "/upload/youtube/v3/thumbnails/set" || r.URL.Query().Get("videoId") != id || r.URL.Query().Get("uploadType") != "media" || r.Header.Get("Content-Type") != img.MIME || !bytes.Equal(data, img.data) {
						t.Error("invalid image request")
					}
					if !tc.ok {
						http.Error(w, "forbidden", 403)
						return
					}
					fmt.Fprint(w, `{"items":[{"high":{"url":"new"}}]}`)
				default:
					t.Error(r.Method)
				}
			})
			got, err := y.thumbnail(id, "owner", tc.image)
			if (err == nil) != tc.ok || (len(posted) == 1) != tc.post {
				t.Fatalf("posts=%d result=%v err=%v", len(posted), got, err)
			}
			if tc.ok && got["updated"] != tc.post {
				t.Fatal(got)
			}
		})
	}
}
