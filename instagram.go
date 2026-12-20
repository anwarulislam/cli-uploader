package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zalando/go-keyring"
)

func (m metadata) reelCaption() string {
	if m.Title == "" {
		return m.Description
	}
	if m.Description == "" {
		return m.Title
	}
	return m.Title + "\n\n" + m.Description
}

func (m *metadata) validateInstagram(dry bool) error {
	if m.Schedule != "" {
		return fail("SCHEDULE", "Instagram Reels publish immediately. Omit --schedule.")
	}
	if dry && m.Visibility == "" {
		m.Visibility = "public"
	}
	if m.Visibility != "public" {
		return fail("VALIDATION", "Instagram publishes immediately. Specify --visibility public to post a Reel.")
	}
	if m.ShareToFeed == nil {
		m.ShareToFeed = new(bool)
	}
	m.Title = strings.TrimSpace(m.Title)
	text := m.reelCaption()
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > 2200 {
		return fail("VALIDATION", "Use a valid Instagram caption of at most 2200 characters including title and hashtags")
	}
	return nil
}

func validateReel(v video) error {
	if (v.MIME != "video/mp4" && v.MIME != "video/quicktime") || (v.Codec != "h264" && v.Codec != "hevc") || v.Width > 1920 || v.Seconds < 3 || v.Seconds > 900 || v.Bytes > 1_000_000_000 {
		return fail("VIDEO", "Reels require MP4 or MOV with H.264 or HEVC, 3–900 seconds, up to 1920 pixels wide and 1 GB")
	}
	return nil
}

// Local video upload uses the Instagram API with Facebook Login. Bind the
// credential to both the authorizing Page and the linked Instagram account.
type instagramKey struct{ Page, Token string }
type instagram struct {
	client    *http.Client
	token, id string
	sleep     func(time.Duration)
}

func (s *store) loginInstagram(name, page, path, source string) (account, error) {
	var token string
	if source != "" {
		a, e := s.get(source)
		if e != nil {
			return account{}, e
		}
		fb, e := connectFacebook(a)
		if e != nil {
			return account{}, e
		}
		page, token = fb.page, fb.token
	} else {
		var e error
		token, e = readMetaToken(path)
		if e != nil {
			return account{}, e
		}
	}
	key := instagramKey{page, token}
	_, a, e := key.verify(name)
	if e != nil {
		return account{}, e
	}
	raw, _ := json.Marshal(key)
	return s.saveAccount(a, string(raw))
}

func connectInstagram(a account) (instagram, error) {
	if a.Platform != "instagram" {
		return instagram{}, fail("ACCOUNT", "Choose an Instagram account for this command")
	}
	value, e := keyring.Get(a.service(), a.Name)
	var key instagramKey
	if e != nil || json.Unmarshal([]byte(value), &key) != nil || key.Token == "" || !digits.MatchString(key.Page) {
		return instagram{}, fail("KEYRING", "Unlock your credential store or run auth instagram again")
	}
	ig, live, e := key.verify(a.Name)
	if e != nil {
		return instagram{}, e
	}
	if live.Channel != a.Channel {
		return instagram{}, fail("ACCOUNT", "The Page is now linked to a different Instagram account. Choose a new alias.")
	}
	return ig, nil
}

func (k instagramKey) verify(name string) (instagram, account, error) {
	ig := instagram{client: &http.Client{Timeout: 30 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, token: k.Token, sleep: time.Sleep}
	var page struct {
		ID     string
		Linked struct{ ID, Username string } `json:"instagram_business_account"`
	}
	if e := ig.graph(k.Page+"?fields=id,instagram_business_account%7Bid,username%7D", nil, &page); e != nil {
		return ig, account{}, e
	}
	if page.ID != k.Page || !digits.MatchString(page.Linked.ID) || page.Linked.Username == "" {
		return ig, account{}, fail("ACCOUNT", "Check that this Page is linked to an Instagram Business or Creator account and the token grants instagram_basic")
	}
	ig.id = page.Linked.ID
	return ig, account{Platform: "instagram", Name: name, Channel: ig.id, Title: "@" + page.Linked.Username}, nil
}

func (ig instagram) graph(path string, form url.Values, out any) error {
	var req *http.Request
	var e error
	if form == nil {
		req, e = http.NewRequest("GET", graphAPI+path, nil)
	} else {
		req, e = http.NewRequest("POST", graphAPI+path, strings.NewReader(form.Encode()))
		if e == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	}
	if e != nil {
		return e
	}
	client := *ig.client
	client.Timeout = 45 * time.Second
	return graphRequest(&client, req, "Bearer "+ig.token, "Instagram", out)
}

func (ig instagram) status(id string) (object, error) {
	var data struct {
		ID, Permalink, Timestamp string
		Owner                    struct{ ID string }
	}
	if e := ig.graph(id+"?fields=id,owner,permalink,timestamp", nil, &data); e != nil {
		return nil, e
	}
	if data.ID != id || data.Owner.ID != ig.id {
		return nil, fail("NOT_FOUND", "This media does not belong to the connected Instagram account")
	}
	return object{"platform": "instagram", "videoId": id, "url": data.Permalink, "published": true, "timestamp": data.Timestamp}, nil
}

func (ig instagram) containerStatus(id string) (string, error) {
	var data struct {
		ID   string
		Code string `json:"status_code"`
	}
	if e := ig.graph(id+"?fields=id,status_code", nil, &data); e != nil {
		return "", e
	}
	if data.ID != id || data.Code == "" {
		return "", fail("INSTAGRAM", "Missing Instagram processing status")
	}
	return data.Code, nil
}

var reelUploadURL = regexp.MustCompile(`^https://rupload\.facebook\.com/ig-api-upload/v[0-9]+\.[0-9]+/([0-9]+)$`)

func (ig instagram) transfer(p plan) (string, error) {
	v := p.Video
	f, e := os.Open(v.Path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	form := url.Values{"media_type": {"REELS"}, "upload_type": {"resumable"}, "caption": {p.Meta.reelCaption()}, "share_to_feed": {strconv.FormatBool(*p.Meta.ShareToFeed)}}
	var container struct{ ID, URI string }
	if e = ig.graph(ig.id+"/media", form, &container); e != nil {
		return "", e
	}
	match := reelUploadURL.FindStringSubmatch(container.URI)
	if match == nil || match[1] != container.ID {
		return "", fail("SESSION", "Unexpected Instagram upload URL or container ID")
	}
	if e = v.unchanged(); e != nil {
		return "", e
	}
	req, e := http.NewRequest("POST", container.URI, f)
	if e != nil {
		return "", e
	}
	req.ContentLength = v.Bytes
	req.Header.Set("file_size", strconv.FormatInt(v.Bytes, 10))
	req.Header.Set("offset", "0")
	req.Header.Set("Content-Type", "application/octet-stream")
	var reply struct{ Success bool }
	if e = graphRequest(ig.client, req, "OAuth "+ig.token, "Instagram", &reply); e != nil {
		return "", e
	}
	if !reply.Success {
		return "", fail("INSTAGRAM", "Instagram did not confirm the transfer")
	}
	return container.ID, nil
}

func (ig instagram) publish(s *store, p plan) (object, error) {
	j, e := s.acquire(p, ig.id)
	if e != nil {
		return nil, e
	}
	defer j.lock.Close()
	if e = p.Video.unchanged(); e != nil {
		return nil, e
	}
	// A container cannot publish on its own. A failed binary transfer may be
	// restarted, but once processing starts we reuse the same container.
	phase, id, _ := strings.Cut(j.session, ":")
	if j.session == "" {
		id, e = ig.transfer(p)
		if e != nil {
			return nil, e
		}
		phase = "processing"
		if e = j.save(phase + ":" + id); e != nil {
			return nil, e
		}
	}
	if !digits.MatchString(id) || (phase != "processing" && phase != "publishing") {
		return nil, fail("SESSION", "Invalid saved Instagram session")
	}
	details := object{"containerId": id, "fingerprint": j.key}
	uncertain := &problem{"CONFLICT", "Publication outcome unknown. Check status with --container and inspect Instagram before clearing this job.", details}
	if phase == "publishing" {
		return nil, uncertain
	}
	for attempt := 0; ; attempt++ {
		code, e := ig.containerStatus(id)
		if e != nil {
			return nil, e
		}
		switch code {
		case "IN_PROGRESS":
			if attempt >= 5 {
				return nil, &problem{"INTERRUPTED", "Instagram is still processing. Repeat the same command to continue.", details}
			}
			ig.sleep(time.Minute)
			continue
		case "FINISHED":
		case "PUBLISHED":
			return nil, uncertain
		case "EXPIRED", "ERROR":
			return nil, &problem{code, "Instagram could not process this container. Check the video and Instagram before clearing the job.", details}
		default:
			return nil, &problem{"SESSION", "Unknown Instagram processing status", details}
		}
		break
	}
	if e = p.Video.unchanged(); e != nil {
		return nil, e
	}
	// Mark before the write. A crash or ambiguous response must never replay it.
	if e = j.save("publishing:" + id); e != nil {
		return nil, e
	}
	var media struct{ ID string }
	if e = ig.graph(ig.id+"/media_publish", url.Values{"creation_id": {id}}, &media); e != nil || !digits.MatchString(media.ID) {
		if e != nil {
			uncertain.Message += " " + e.Error()
		}
		return nil, uncertain
	}
	out := object{"platform": "instagram", "videoId": media.ID, "containerId": id, "visibility": "public", "published": true, "uploadStatus": "published"}
	if e = j.complete(media.ID); e != nil {
		return nil, &problem{"PARTIAL", "Reel published but history could not be saved.", out}
	}
	// The media ID confirms publication even if the permalink is not readable yet.
	if live, e := ig.status(media.ID); e == nil {
		out["url"] = live["url"]
		out["timestamp"] = live["timestamp"]
	}
	return out, nil
}
