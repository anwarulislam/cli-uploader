package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/zalando/go-keyring"
)

const graphAPI = "https://graph.facebook.com/v27.0/"

func facebookURL(id string) string { return "https://www.facebook.com/watch/?v=" + id }

func (m *metadata) validateFacebook(platform string) error {
	m.Title = strings.TrimSpace(m.Title)
	if m.Title == "" || strings.ContainsRune(m.Title+m.Description, 0) || !utf8.ValidString(m.Title+m.Description) {
		return fail("VALIDATION", "Provide a title and valid UTF-8 text without nulls")
	}
	if platform == "facebook-profile" {
		return nil
	}
	if m.Schedule != "" {
		when, e := time.Parse(time.RFC3339, m.Schedule)
		if e != nil || (m.Visibility != "" && m.Visibility != "scheduled") {
			return fail("SCHEDULE", "For scheduled Facebook publication, omit visibility and supply an RFC3339 time with a timezone")
		}
		m.Visibility = "scheduled"
		m.Schedule = when.UTC().Truncate(time.Second).Format(time.RFC3339)
		return checkFacebookSchedule(*m)
	}
	switch m.Visibility {
	case "":
		m.Visibility = "draft"
	case "public", "draft":
	default:
		return fail("VALIDATION", "Choose draft or public for a Facebook Page")
	}
	return nil
}

func checkFacebookSchedule(m metadata) error {
	if m.Schedule == "" {
		return nil
	}
	now := time.Now().UTC()
	when, e := time.Parse(time.RFC3339, m.Schedule)
	if e != nil || when.Before(now.Add(10*time.Minute)) || when.After(now.AddDate(0, 6, 0)) {
		return fail("SCHEDULE", "Choose a Facebook publication time between 10 minutes and 6 months from now, allowing time for upload")
	}
	return nil
}

func facebookPreview(p plan) object {
	m := object{"title": p.Meta.Title, "description": p.Meta.Description, "visibility": p.Meta.Visibility}
	if p.Meta.Schedule != "" {
		m["schedule"] = p.Meta.Schedule
	}
	return object{"platform": p.Platform, "account": p.Account, "metadata": m, "video": p.Video, "dryRun": true}
}

type profileResult struct {
	Platform             string `json:"platform"`
	DryRun               bool   `json:"dryRun"`
	Video                video  `json:"video"`
	PostText             string `json:"postText"`
	URL                  string `json:"url"`
	Uploaded             bool   `json:"uploaded"`
	ManualActionRequired bool   `json:"manualActionRequired"`
	Instructions         string `json:"instructions"`
}

func (p profileResult) String() string {
	// Keep line breaks for copying while filtering terminal control sequences.
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, p.PostText)
	return fmt.Sprintf("Facebook profile · No video uploaded\n%s\nFile %q\nSHA-256 %s\n\n%s", p.Instructions, p.Video.Path, p.Video.SHA, text)
}

// A browser session chooses the profile and audience. Never claim a transfer.
func profilePost(p plan, launch func(string) error) (*profileResult, error) {
	const dest = "https://www.facebook.com/me/"
	text := p.Meta.Title
	if p.Meta.Description != "" {
		text += "\n\n" + p.Meta.Description
	}
	if !p.DryRun {
		if e := launch(dest); e != nil {
			return nil, e
		}
	}
	return &profileResult{
		Platform: p.Platform, DryRun: p.DryRun, Video: p.Video, PostText: text, URL: dest,
		ManualActionRequired: true,
		Instructions:         "Confirm your profile in Facebook, choose Photo/video, attach the file, paste the post text, select the audience and publish.",
	}, nil
}

type facebook struct {
	client      *http.Client
	page, token string
}

func newFacebook(page, token string) facebook {
	return facebook{
		client: &http.Client{
			Timeout:       5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		page: page, token: token,
	}
}

func readMetaToken(path string) (string, error) {
	f := os.Stdin
	if path != "-" {
		var e error
		f, e = os.Open(path)
		if e != nil {
			return "", e
		}
		defer f.Close()
	}
	raw, e := io.ReadAll(io.LimitReader(f, 16385))
	token := strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF"))
	if e != nil || len(raw) > 16384 || token == "" || strings.ContainsAny(token, " \r\n\t") {
		return "", fail("INVALID_FILE", "Expected a plain-text Meta access token")
	}
	return token, nil
}

func (s *store) loginFacebook(name, page, path string) (account, error) {
	token, e := readMetaToken(path)
	if e != nil {
		return account{}, e
	}
	a, e := newFacebook(page, token).verify(name)
	if e != nil {
		return account{}, e
	}
	return s.saveAccount(a, token)
}

func connectFacebook(a account) (facebook, error) {
	if a.Platform != "facebook" {
		return facebook{}, fail("ACCOUNT", "Choose a Facebook Page account")
	}
	token, e := keyring.Get(a.service(), a.Name)
	if e != nil || token == "" {
		return facebook{}, fail("KEYRING", "Unlock the OS credential store or run auth facebook again")
	}
	fb := newFacebook(a.Channel, token)
	_, e = fb.verify(a.Name)
	return fb, e
}

func (fb facebook) verify(name string) (account, error) {
	// category is a Page field. A personal user token must not pass this check.
	var page struct{ ID, Name, Category string }
	if e := fb.get("me?fields=id,name,category", &page); e != nil {
		return account{}, e
	}
	if page.ID != fb.page || !digits.MatchString(page.ID) || page.Category == "" || page.Name == "" {
		return account{}, fail("ACCOUNT", "Use a Page access token matching the selected Facebook Page ID")
	}
	return account{Platform: "facebook", Name: name, Channel: page.ID, Title: page.Name}, nil
}

func (fb facebook) get(path string, out any) error {
	req, e := http.NewRequest("GET", graphAPI+path, nil)
	if e != nil {
		return e
	}
	return fb.do(req, out)
}

func (fb facebook) do(req *http.Request, out any) error {
	return graphRequest(fb.client, req, "Bearer "+fb.token, "Facebook", out)
}

func graphRequest(client *http.Client, req *http.Request, authorization, provider string, out any) error {
	req.Header.Set("Authorization", authorization)
	code := strings.ToUpper(provider)
	r, e := client.Do(req)
	if e != nil {
		return fail("NETWORK", provider+" request failed. Check connectivity.")
	}
	defer r.Body.Close()
	var body struct{ Error *struct{ Code int } }
	raw, e := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if e != nil || json.Unmarshal(raw, &body) != nil {
		return fail(code, "Unreadable "+provider+" response")
	}
	if r.StatusCode/100 != 2 || body.Error != nil {
		// Graph error messages may echo credentials. Return only numeric identifiers.
		msg := fmt.Sprintf("%s returned HTTP %d", provider, r.StatusCode)
		if body.Error != nil {
			switch body.Error.Code {
			case 190:
				return fail("AUTH", provider+" token expired or invalid. Run auth "+strings.ToLower(provider)+" with a fresh token.")
			case 10, 200:
				if provider == "Instagram" {
					return fail("SCOPE", "Check instagram_basic, instagram_content_publish and access to the linked Page")
				}
				return fail("SCOPE", "Check the Facebook app permissions and Page content creation access")
			}
			msg += fmt.Sprintf(" (Graph error %d)", body.Error.Code)
		}
		return fail(code, msg)
	}
	if json.Unmarshal(raw, out) != nil {
		return fail(code, "Unexpected "+provider+" response")
	}
	return nil
}

func (fb facebook) status(id string) (object, error) {
	var v struct {
		ID     string
		From   struct{ ID string }
		Status struct {
			VideoStatus string `json:"video_status"`
		}
		Published *bool
	}
	if e := fb.get(id+"?fields=id,from,status,published", &v); e != nil {
		return nil, e
	}
	if v.ID != id || v.From.ID != fb.page {
		return nil, fail("NOT_FOUND", "Video not found on this Page")
	}
	return object{"videoId": id, "url": facebookURL(id), "processing": v.Status.VideoStatus, "published": v.Published}, nil
}

// Graph supplies the next byte range in each response. Persist only identifiers
// and offsets, never the Page token or a server-supplied destination URL.
type facebookRange struct {
	Start int64 `json:"start_offset,string"`
	End   int64 `json:"end_offset,string"`
}
type facebookSession struct {
	ID      string `json:"upload_session_id"`
	VideoID string `json:"video_id"`
	facebookRange
	Finishing bool `json:"finishing"`
}

func (s facebookSession) valid(size int64) bool {
	return digits.MatchString(s.ID) && digits.MatchString(s.VideoID) &&
		s.Start >= 0 && s.End <= size && (s.Start < s.End || s.Start == size && s.End == size)
}
func (s facebookSession) save(j *job) error {
	raw, e := json.Marshal(s)
	if e != nil {
		return e
	}
	return j.save(string(raw))
}

// Stream the server-requested chunk between the multipart header and footer.
func (fb facebook) post(fields map[string]string, data *io.SectionReader, out any) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if e := mw.WriteField(k, v); e != nil {
			return e
		}
	}
	var body io.Reader = &buf
	var size int64
	if data != nil {
		if _, e := mw.CreateFormFile("video_file_chunk", "chunk"); e != nil {
			return e
		}
		size = data.Size()
	}
	boundary := buf.Len()
	if e := mw.Close(); e != nil {
		return e
	}
	if data != nil {
		body = io.MultiReader(bytes.NewReader(buf.Bytes()[:boundary]), data, bytes.NewReader(buf.Bytes()[boundary:]))
	}
	req, e := http.NewRequest("POST", graphAPI+fb.page+"/videos", body)
	if e != nil {
		return e
	}
	req.ContentLength = int64(buf.Len()) + size
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return fb.do(req, out)
}

func (fb facebook) publish(s *store, p plan) (result, error) {
	var out result
	j, e := s.acquire(p, fb.page)
	if e != nil {
		return out, e
	}
	defer j.lock.Close()
	v := p.Video
	if e = v.unchanged(); e != nil {
		return out, e
	}
	f, e := os.Open(v.Path)
	if e != nil {
		return out, e
	}
	defer f.Close()
	var session facebookSession
	if j.session == "" {
		if e = fb.post(map[string]string{"upload_phase": "start", "file_size": strconv.FormatInt(v.Bytes, 10)}, nil, &session); e != nil {
			return out, e
		}
		if !session.valid(v.Bytes) || session.Start != 0 || session.Finishing {
			return out, fail("SESSION", "Invalid Facebook upload session")
		}
		if e = session.save(j); e != nil {
			return out, e
		}
	} else if json.Unmarshal([]byte(j.session), &session) != nil || !session.valid(v.Bytes) {
		return out, fail("SESSION", "Unreadable Facebook upload session")
	}
	out = result{ID: session.VideoID, URL: facebookURL(session.VideoID), Visibility: p.Meta.Visibility, PublishAt: p.Meta.Schedule, Status: "unknown"}
	uncertain := &problem{"CONFLICT", "Facebook may have accepted the video. Check status and Meta Business Suite before clearing this job.", out}
	if session.Finishing {
		return out, uncertain
	}

	for session.Start < v.Bytes {
		if e = v.unchanged(); e != nil {
			return out, e
		}
		var next facebookRange
		fields := map[string]string{"upload_phase": "transfer", "upload_session_id": session.ID, "start_offset": strconv.FormatInt(session.Start, 10)}
		data := io.NewSectionReader(f, session.Start, session.End-session.Start)
		if e = fb.post(fields, data, &next); e != nil {
			if err, ok := e.(*problem); ok && err.Code == "NETWORK" {
				return out, fail("INTERRUPTED", "Repeat the identical command to resume the Facebook session")
			}
			return out, e
		}
		if next.Start != session.End {
			return out, fail("SESSION", "Inconsistent Facebook upload offset")
		}
		session.facebookRange = next
		if !session.valid(v.Bytes) {
			return out, fail("SESSION", "Invalid Facebook upload range")
		}
		if e = session.save(j); e != nil {
			return out, e
		}
	}
	if e = v.unchanged(); e != nil {
		return out, e
	}
	if e = checkFacebookSchedule(p.Meta); e != nil {
		return out, e
	}
	fields := map[string]string{
		"upload_phase": "finish", "upload_session_id": session.ID,
		"title": p.Meta.Title, "description": p.Meta.Description, "published": "false",
	}
	switch p.Meta.Visibility {
	case "public":
		fields["published"] = "true"
	case "draft":
		fields["unpublished_content_type"] = "DRAFT"
	case "scheduled":
		when, e := time.Parse(time.RFC3339, p.Meta.Schedule)
		if e != nil {
			return out, fail("SCHEDULE", "Invalid Facebook schedule")
		}
		fields["scheduled_publish_time"] = strconv.FormatInt(when.Unix(), 10)
		fields["unpublished_content_type"] = "SCHEDULED"
	default:
		return out, fail("VALIDATION", "Unknown Facebook publication mode")
	}
	// A crash or lost response after finish must never trigger another post.
	session.Finishing = true
	if e = session.save(j); e != nil {
		return out, e
	}
	var reply struct{ Success bool }
	if e = fb.post(fields, nil, &reply); e != nil || !reply.Success {
		if e != nil {
			uncertain.Message += " " + e.Error()
		}
		return out, uncertain
	}
	out.Status = "uploaded"
	if e = j.complete(out.ID); e != nil {
		return out, &problem{"PARTIAL", "Facebook accepted the video but history could not be saved.", out}
	}
	return out, nil
}
