package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const uploadAPI = "https://www.googleapis.com/upload/youtube/v3/"
const chunk = 8 << 20

var idRE = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var rangeRE = regexp.MustCompile(`^bytes=0-([0-9]+)$`)

type youtube struct {
	client *http.Client
	sleep  func(time.Duration)
}
type result struct {
	ID         string `json:"videoId"`
	URL        string `json:"url"`
	Visibility string `json:"visibility"`
	PublishAt  string `json:"publishAt,omitempty"`
	Status     string `json:"uploadStatus"`
	CaptionID  string `json:"captionId,omitempty"`
}

func validSession(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.User == nil && (u.Host == "www.googleapis.com" || u.Host == "youtube.googleapis.com") && u.Path == "/upload/youtube/v3/videos"
}
func (y youtube) start(p plan) (string, error) {
	m := p.Meta
	state := map[string]any{"privacyStatus": m.Visibility}
	if m.Schedule != "" {
		state["publishAt"] = m.Schedule
	}
	if m.Kids != nil {
		state["selfDeclaredMadeForKids"] = *m.Kids
	}
	if m.Synthetic != nil {
		state["containsSyntheticMedia"] = *m.Synthetic
	}
	body, _ := json.Marshal(map[string]any{"snippet": map[string]any{"title": m.Title, "description": m.Description, "tags": m.Tags, "categoryId": m.Category}, "status": state})
	req, e := http.NewRequest("POST", uploadAPI+"videos?uploadType=resumable&part=snippet,status&notifySubscribers="+strconv.FormatBool(m.Notify), bytes.NewReader(body))
	if e != nil {
		return "", e
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Upload-Content-Length", strconv.FormatInt(p.Video.Bytes, 10))
	req.Header.Set("X-Upload-Content-Type", p.Video.MIME)
	r, e := y.client.Do(req)
	if e != nil {
		return "", fail("NETWORK", "Could not initialize YouTube session")
	}
	defer r.Body.Close()
	if r.StatusCode/100 != 2 {
		return "", apiError(r)
	}
	session := r.Header.Get("Location")
	if !validSession(session) {
		return "", fail("SESSION", "Invalid YouTube session URL")
	}
	return session, nil
}
func future(m metadata) error {
	if m.Schedule != "" {
		when, e := time.Parse(time.RFC3339, m.Schedule)
		if e != nil || !time.Now().Before(when) {
			return fail("SCHEDULE", "Publication time passed. Check YouTube Studio before continuing.")
		}
	}
	return nil
}
func (y youtube) transfer(p plan, j *job) (result, error) {
	var out result
	if e := future(p.Meta); e != nil {
		return out, e
	}
	v := p.Video
	if e := v.unchanged(); e != nil {
		return out, e
	}
	f, e := os.Open(v.Path)
	if e != nil {
		return out, e
	}
	defer f.Close()
	session := j.session
	probe := session != ""
	if !probe {
		session, e = y.start(p)
		if e != nil {
			return out, e
		}
		if e = j.save(session); e != nil {
			return out, e
		}
	}
	if !validSession(session) {
		return out, fail("SESSION", "Unexpected upload host")
	}
	var pos int64
	failures := 0
	retry := func(after string) error {
		if failures >= 5 {
			return fail("INTERRUPTED", "Transfer paused. Repeat the identical command to resume.")
		}
		delay := time.Second << failures
		failures++
		if n, e := strconv.Atoi(after); e == nil && n > 0 {
			if n > 60 {
				return fail("INTERRUPTED", "Resume after "+strconv.Itoa(n)+" seconds")
			}
			delay = max(delay, time.Duration(n)*time.Second)
		}
		y.sleep(delay)
		return nil
	}
	// Probe on restart or an ambiguous PUT, including loss of the final response.
	for {
		if e = v.unchanged(); e != nil {
			return out, e
		}
		if e = future(p.Meta); e != nil {
			return out, e
		}
		end := min(pos+chunk, v.Bytes)
		req, e := http.NewRequest("PUT", session, nil)
		if e != nil {
			return out, fail("SESSION", "Malformed session URL")
		}
		req.Header.Set("Content-Type", v.MIME)
		if probe {
			req.Header.Set("Content-Range", fmt.Sprintf("bytes */%d", v.Bytes))
		} else {
			req.Body = io.NopCloser(io.NewSectionReader(f, pos, end-pos))
			req.ContentLength = end - pos
			req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", pos, end-1, v.Bytes))
		}
		r, e := y.client.Do(req)
		if e != nil || r.StatusCode == 408 || r.StatusCode == 429 || r.StatusCode >= 500 {
			after := ""
			if r != nil {
				after = r.Header.Get("Retry-After")
				r.Body.Close()
			}
			if e = retry(after); e != nil {
				return out, e
			}
			probe = true
			continue
		}
		if r.StatusCode == 308 {
			r.Body.Close()
			var next int64
			if raw := r.Header.Get("Range"); raw != "" {
				match := rangeRE.FindStringSubmatch(raw)
				if match == nil {
					return out, fail("SESSION", "Invalid resume range")
				}
				last, e := strconv.ParseInt(match[1], 10, 64)
				if e != nil || last >= v.Bytes {
					return out, fail("SESSION", "Invalid offset")
				}
				next = last + 1
			}
			if next < pos || (!probe && next > end) {
				return out, fail("SESSION", "Inconsistent resume range")
			}
			if next > pos {
				failures = 0
			} else if !probe || next == v.Bytes {
				if e = retry(r.Header.Get("Retry-After")); e != nil {
					return out, e
				}
			}
			pos = next
			probe = pos == v.Bytes
			continue
		}
		defer r.Body.Close()
		if r.StatusCode == 404 || r.StatusCode == 410 {
			return out, fail("EXPIRED", "Session expired. Verify the video is absent in Studio before clearing.")
		}
		if r.StatusCode/100 != 2 {
			return out, apiError(r)
		}
		var response struct {
			ID     string
			Status struct{ PrivacyStatus, PublishAt, UploadStatus string }
		}
		if json.NewDecoder(r.Body).Decode(&response) != nil || !idRE.MatchString(response.ID) {
			return out, fail("SESSION", "Missing video ID. Check Studio before retrying.")
		}
		out = result{ID: response.ID, URL: "https://youtu.be/" + response.ID, Visibility: response.Status.PrivacyStatus, PublishAt: response.Status.PublishAt, Status: response.Status.UploadStatus}
		if out.Visibility == "" {
			out.Visibility = p.Meta.Visibility
		}
		if out.Status == "" {
			out.Status = "uploaded"
		}
		if e = j.complete(out.ID); e != nil {
			return out, &problem{"PARTIAL", "Upload succeeded but could not save history. Check Studio.", out}
		}
		return out, nil
	}
}
func (y youtube) captions(id, file, language string) (string, error) {
	_, data, e := readCaptions(file, language)
	if e != nil {
		return "", e
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part := func(mime string, data []byte) error {
		w, e := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {mime}})
		if e != nil {
			return e
		}
		_, e = w.Write(data)
		return e
	}
	meta, _ := json.Marshal(map[string]any{"snippet": map[string]any{"videoId": id, "language": language, "name": "", "isDraft": false}})
	if e = part("application/json; charset=UTF-8", meta); e != nil {
		return "", e
	}
	if e = part("application/octet-stream", data); e != nil {
		return "", e
	}
	if e = mw.Close(); e != nil {
		return "", e
	}
	r, e := y.client.Post(uploadAPI+"captions?part=snippet&uploadType=multipart", "multipart/related; boundary="+mw.Boundary(), &buf)
	if e != nil {
		return "", fail("CAPTIONS", "Unknown caption status. Inspect Studio.")
	}
	defer r.Body.Close()
	if r.StatusCode/100 != 2 {
		return "", apiError(r)
	}
	var track struct{ ID string }
	if json.NewDecoder(r.Body).Decode(&track) != nil || track.ID == "" {
		return "", fail("CAPTIONS", "Missing caption ID. Inspect Studio.")
	}
	return track.ID, nil
}
func (y youtube) publish(s *store, a account, p plan) (any, error) {
	if p.Meta.Captions != "" && a.Captions == 0 {
		return nil, fail("SCOPE", "Sign in with auth youtube --captions")
	}
	j, e := s.acquire(p, a.Channel)
	if e != nil {
		return nil, e
	}
	defer j.lock.Close()
	out, e := y.transfer(p, j)
	if e != nil {
		return nil, e
	}
	if p.Meta.Captions != "" {
		out.CaptionID, e = y.captions(out.ID, p.Meta.Captions, p.Meta.Language)
		if e != nil {
			return nil, &problem{"PARTIAL", "Video uploaded. Check Studio before retrying captions only. " + e.Error(), out}
		}
	}
	return out, nil
}
func (y youtube) status(id string) (any, error) {
	var list struct {
		Items []struct {
			Status            map[string]any
			ProcessingDetails struct{ ProcessingStatus string }
		}
	}
	if e := getJSON(y.client, api+"videos?part=status,processingDetails&id="+url.QueryEscape(id), &list); e != nil {
		return nil, e
	}
	if len(list.Items) == 0 {
		return nil, fail("NOT_FOUND", "No video visible to this account")
	}
	first := list.Items[0]
	return map[string]any{"videoId": id, "status": first.Status, "processing": strings.TrimSpace(first.ProcessingDetails.ProcessingStatus)}, nil
}
