package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"

	"github.com/spf13/cobra"
)

type cover struct {
	MIME   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Bytes  int    `json:"bytes"`
	SHA    string `json:"sha256"`
	data   []byte
}

func readCover(path, expected string) (*cover, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	const limit = 50 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fail("VALIDATION", "Choose a PNG or JPEG file up to 50 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if len(data) > limit || err != nil || (format != "png" && format != "jpeg") {
		return nil, fail("VALIDATION", "Choose a PNG or JPEG file up to 50 MiB")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if expected != "" && expected != hash {
		return nil, fail("CHANGED", "Thumbnail differs from the preview")
	}
	return &cover{MIME: "image/" + format, Width: config.Width, Height: config.Height, Bytes: len(data), SHA: hash, data: data}, nil
}

func (a *app) thumbnailCommand() *cobra.Command {
	var dry bool
	var expected string
	c := &cobra.Command{Use: "thumbnail VIDEO_ID [IMAGE]", Short: "Show the current thumbnail or replace it with a PNG or JPEG", Args: cobra.RangeArgs(1, 2)}
	c.Flags().BoolVar(&dry, "dry-run", false, "Inspect a local thumbnail offline")
	c.Flags().StringVar(&expected, "expect-sha256", "", "Require the exact image from the preview")
	c.RunE = func(_ *cobra.Command, args []string) error {
		id := args[0]
		if !idRE.MatchString(id) || !aliasRE.MatchString(a.alias) {
			return fail("USAGE", "Use an 11-character video ID and a valid account alias")
		}
		var img *cover
		if len(args) == 2 {
			var err error
			img, err = readCover(args[1], expected)
			if err != nil {
				return err
			}
			if dry {
				a.data = object{"videoId": id, "account": a.alias, "image": img, "dryRun": true}
				return nil
			}
		} else if dry || expected != "" {
			return fail("USAGE", "Supply IMAGE with --dry-run or --expect-sha256")
		}
		db, err := openStore()
		if err != nil {
			return err
		}
		defer db.Close()
		y, ac, err := a.online(db, false)
		if err != nil {
			return err
		}
		a.data, err = y.thumbnail(id, ac.Channel, img)
		return err
	}
	return c
}

func (y youtube) thumbnail(id, channel string, img *cover) (object, error) {
	var list struct {
		Items []struct {
			ID      string
			Snippet struct {
				ChannelID, Title, CategoryID string
				Thumbnails                   object
			}
			ProcessingDetails struct{ ProcessingStatus string }
		}
	}
	if err := getJSON(y.client, api+"videos?part=snippet,processingDetails&id="+id, &list); err != nil {
		return nil, err
	}
	if len(list.Items) != 1 || list.Items[0].ID != id || list.Items[0].Snippet.ChannelID != channel {
		return nil, fail("NOT_FOUND", "Video not found on the selected channel")
	}
	v := list.Items[0]
	result := object{"videoId": id, "channelId": channel, "title": v.Snippet.Title, "processing": v.ProcessingDetails.ProcessingStatus, "thumbnails": v.Snippet.Thumbnails, "updated": false}
	if img == nil {
		return result, nil
	}
	if v.ProcessingDetails.ProcessingStatus != "succeeded" {
		return nil, fail("PROCESSING", "Wait for successful video processing before setting a thumbnail")
	}
	if v.Snippet.CategoryID == "30" && img.Bytes > 2<<20 {
		return nil, fail("VALIDATION", "Movies thumbnails must be at most 2 MiB")
	}
	// Send the same bytes we hashed. Do not retry an ambiguous write.
	res, err := y.client.Post("https://youtube.googleapis.com/upload/youtube/v3/thumbnails/set?uploadType=media&videoId="+id, img.MIME, bytes.NewReader(img.data))
	if err != nil {
		return nil, fail("NETWORK", "Thumbnail outcome unknown. Inspect the existing thumbnail before retrying.")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, apiError(res)
	}
	var reply struct{ Items []object }
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply) != nil || len(reply.Items) != 1 || len(reply.Items[0]) == 0 {
		return nil, fail("YOUTUBE", "Check the existing thumbnail before retrying. YouTube returned an unexpected response.")
	}
	result["thumbnails"] = reply.Items[0]
	result["updated"] = true
	result["image"] = img
	return result, nil
}
