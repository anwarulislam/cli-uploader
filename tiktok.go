package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type tikTok struct{ id, token string }

var tikTokID = regexp.MustCompile(`^[a-zA-Z0-9_~.-]{1,64}$`)

const tikTokNext = "Open the TikTok inbox notification to edit the caption, choose an audience and post."

func (a *app) tikTokDraft(v video, dry bool) (any, error) {
	switch strings.ToLower(filepath.Ext(v.Path)) {
	case ".mp4", ".mov", ".webm":
	default:
		return nil, fail("VIDEO", "TikTok drafts require MP4, MOV or WebM")
	}
	switch v.Codec {
	case "h264", "hevc", "vp8", "vp9":
	default:
		return nil, fail("VIDEO", "Use H.264, HEVC, VP8 or VP9 for TikTok")
	}
	if v.Width < 360 || v.Height < 360 || v.Width > 4096 || v.Height > 4096 || v.Seconds > 600 || v.Bytes > 4_000_000_000 {
		return nil, fail("VIDEO", "TikTok requires 360–4096 pixels on each side, at most 10 minutes and up to 4 GB")
	}
	if dry {
		return object{"platform": "tiktok", "account": a.alias, "video": v, "dryRun": true, "metadata": object{"visibility": "draft"}, "nextStep": "Review the file and account before removing --dry-run to send a TikTok draft."}, nil
	}
	s, e := openStore()
	if e != nil {
		return nil, e
	}
	defer s.Close()
	ac, e := s.get(a.alias)
	if e != nil {
		return nil, e
	}
	tt, e := s.connectTikTok(ac)
	if e != nil {
		return nil, e
	}
	var progress io.Writer = io.Discard
	if !a.json {
		progress = a.root.ErrOrStderr()
	}
	return tt.upload(s, plan{"tiktok", a.alias, v, metadata{Visibility: "draft", Title: filepath.Base(v.Path)}, false}, progress)
}

// API responses use an error envelope even for successful requests.
func (tt tikTok) request(path string, payload object, dest any) error {
	method := "GET"
	var body io.Reader
	if payload != nil {
		method = "POST"
		raw, e := json.Marshal(payload)
		if e != nil {
			return e
		}
		body = bytes.NewReader(raw)
	}
	req, e := http.NewRequest(method, tikTokAPI+path, body)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+tt.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	}
	resp, e := tikTokHTTP(45 * time.Second).Do(req)
	if e != nil {
		return fail("NETWORK", "TikTok request failed. Check connectivity.")
	}
	defer resp.Body.Close()
	var envelope struct {
		Data  json.RawMessage
		Error struct{ Code string }
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&envelope) != nil {
		return fail("TIKTOK", "Unreadable TikTok response")
	}
	if resp.StatusCode != 200 || envelope.Error.Code != "ok" {
		switch envelope.Error.Code {
		case "spam_risk_too_many_pending_share":
			return fail("TIKTOK", "Too many pending TikTok drafts. Finish existing drafts or wait before uploading.")
		case "access_token_invalid":
			return fail("AUTH", "TikTok access is invalid. Run auth tiktok again.")
		case "scope_not_authorized":
			return fail("SCOPE", "Authorize user.info.basic and video.upload for this TikTok app")
		case "rate_limit_exceeded":
			return fail("TIKTOK", "TikTok rate limit reached. Try again later.")
		}
		msg := fmt.Sprintf("TikTok returned HTTP %d", resp.StatusCode)
		if aliasRE.MatchString(envelope.Error.Code) {
			msg += " (" + envelope.Error.Code + ")"
		}
		return fail("TIKTOK", msg)
	}
	if json.Unmarshal(envelope.Data, dest) != nil {
		return fail("TIKTOK", "Missing TikTok response data")
	}
	return nil
}

func (tt tikTok) status(s *store, id string) (object, error) {
	var data struct {
		Status string
		Reason string        `json:"fail_reason"`
		Bytes  int64         `json:"uploaded_bytes"`
		Posts  []json.Number `json:"publicaly_available_post_id"`
	}
	if e := tt.request("post/publish/status/fetch/", object{"publish_id": id}, &data); e != nil {
		return nil, e
	}
	result := object{"platform": "tiktok", "publishId": id, "status": data.Status, "uploadedBytes": data.Bytes, "published": data.Status == "PUBLISH_COMPLETE"}
	prefix := "tiktok/" + tt.id + "/"
	var e error
	switch data.Status {
	case "PUBLISH_COMPLETE", "SEND_TO_USER_INBOX":
		// A lost final PUT response can leave a delivered draft marked pending.
		_, e = s.Exec("UPDATE jobs SET videoId=?,session=NULL,updated=CURRENT_TIMESTAMP WHERE instr(key,?)=1 AND session=?", id, prefix, id)
		if data.Status == "SEND_TO_USER_INBOX" {
			result["nextStep"] = tikTokNext
		}
		if len(data.Posts) > 0 {
			ids := make([]string, len(data.Posts))
			for i, n := range data.Posts {
				ids[i] = n.String()
			}
			result["publicPostIds"] = ids
		}
	case "FAILED":
		// A rejected transfer may be cleared after the user checks the inbox.
		_, e = s.Exec("UPDATE jobs SET videoId=NULL,session=?,updated=CURRENT_TIMESTAMP WHERE instr(key,?)=1 AND videoId=?", id, prefix, id)
		result["failReason"] = data.Reason
		result["nextStep"] = "Check the TikTok inbox and history before clearing the pending job."
	case "PROCESSING_UPLOAD", "PROCESSING_DOWNLOAD":
		result["nextStep"] = "Check status again later."
	default:
		return nil, fail("TIKTOK", "Unrecognized TikTok upload status")
	}
	return result, e
}

// TikTok requires floor(size / chunk size). Merge the tail into the last PUT.
func tikTokChunks(size int64) (int64, int64) {
	const chunk = 10_000_000
	if size < 2*chunk {
		return size, 1
	}
	return chunk, size / chunk
}

func (tt tikTok) upload(s *store, p plan, progress io.Writer) (object, error) {
	job, e := s.acquire(p, tt.id)
	if e != nil {
		return nil, e
	}
	defer job.lock.Close()
	if job.session != "" {
		return nil, &problem{"CONFLICT", "Check this TikTok upload with status and inspect the inbox before clearing the pending job.", object{"publishId": job.session, "fingerprint": job.key}}
	}
	v := p.Video
	file, e := os.Open(v.Path)
	if e != nil {
		return nil, e
	}
	defer file.Close()
	if e = v.unchanged(); e != nil {
		return nil, e
	}
	chunk, count := tikTokChunks(v.Bytes)
	var init struct {
		ID  string `json:"publish_id"`
		URL string `json:"upload_url"`
	}
	source := object{"source": "FILE_UPLOAD", "video_size": v.Bytes, "chunk_size": chunk, "total_chunk_count": count}
	if e = tt.request("post/publish/inbox/video/init/", object{"source_info": source}, &init); e != nil {
		return nil, e
	}
	dest, e := url.Parse(init.URL)
	if e != nil || dest.Scheme != "https" || dest.User != nil || dest.Port() != "" || !strings.HasSuffix(dest.Hostname(), ".tiktokapis.com") || !tikTokID.MatchString(init.ID) {
		return nil, fail("TIKTOK", "TikTok returned an invalid upload destination or ID")
	}
	if e = job.save(init.ID); e != nil {
		return nil, e
	}
	details := object{"publishId": init.ID, "fingerprint": job.key}
	client := tikTokHTTP(15 * time.Minute)
	for i := int64(0); i < count; i++ {
		start, end := i*chunk, (i+1)*chunk
		expected := http.StatusPartialContent
		if i == count-1 {
			end = v.Bytes
			expected = http.StatusCreated
		}
		if e = v.unchanged(); e != nil {
			return nil, &problem{"CHANGED", "File changed during the TikTok upload. Check status before retrying.", details}
		}
		req, e := http.NewRequest("PUT", init.URL, io.NewSectionReader(file, start, end-start))
		if e != nil {
			return nil, &problem{"TIKTOK", "Invalid TikTok upload URL", details}
		}
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, v.Bytes))
		req.Header.Set("Content-Type", v.MIME)
		req.ContentLength = end - start
		resp, e := client.Do(req)
		if e != nil {
			return nil, &problem{"CONFLICT", "TikTok transfer interrupted. Check status before retrying.", details}
		}
		resp.Body.Close()
		if resp.StatusCode != expected {
			return nil, &problem{"CONFLICT", fmt.Sprintf("TikTok transfer returned HTTP %d. Check status before retrying.", resp.StatusCode), details}
		}
		fmt.Fprintf(progress, "TikTok upload: %d/%d bytes\n", end, v.Bytes)
	}
	if e = job.complete(init.ID); e != nil {
		return nil, &problem{"PARTIAL", "Transfer accepted but local history update failed. Check status.", details}
	}
	return object{"platform": "tiktok", "account": p.Account, "publishId": init.ID, "published": false, "status": "UPLOADED", "nextStep": tikTokNext}, nil
}
