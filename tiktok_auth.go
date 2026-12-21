package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

const tikTokAPI = "https://open.tiktokapis.com/v2/"
const tikTokScopes = "user.info.basic,video.upload"

type tikTokApp struct {
	Key    string `json:"client_key"`
	Secret string `json:"client_secret"`
}

type tikTokKey struct {
	tikTokApp
	Access, Refresh, OpenID, Scope string
	Expires, RefreshExpires        time.Time
}

func tikTokHTTP(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (k *tikTokKey) exchange(form url.Values) error {
	form.Set("client_key", k.Key)
	form.Set("client_secret", k.Secret)
	resp, e := tikTokHTTP(45*time.Second).PostForm(tikTokAPI+"oauth/token/", form)
	if e != nil {
		return fail("NETWORK", "TikTok token request failed. Check connectivity.")
	}
	defer resp.Body.Close()
	var token struct {
		Access         string `json:"access_token"`
		Refresh        string `json:"refresh_token"`
		OpenID         string `json:"open_id"`
		Expires        int64  `json:"expires_in"`
		RefreshExpires int64  `json:"refresh_expires_in"`
		Scope          string
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&token) != nil || token.Access == "" || token.Refresh == "" || token.Expires <= 0 || token.RefreshExpires <= 0 || token.OpenID == "" {
		return fail("AUTH", "TikTok token exchange failed. Check the app credentials and run auth tiktok again.")
	}
	if k.OpenID != "" && token.OpenID != k.OpenID {
		return fail("ACCOUNT", "TikTok returned a different account")
	}
	for _, scope := range strings.Split(tikTokScopes, ",") {
		if !slices.Contains(strings.Split(token.Scope, ","), scope) {
			return fail("SCOPE", "Allow both user.info.basic and video.upload for this TikTok app")
		}
	}
	now := time.Now()
	k.OpenID, k.Access, k.Refresh, k.Scope = token.OpenID, token.Access, token.Refresh, token.Scope
	k.Expires = now.Add(time.Duration(token.Expires) * time.Second)
	k.RefreshExpires = now.Add(time.Duration(token.RefreshExpires) * time.Second)
	return nil
}

func (s *store) loginTikTok(name, path string, launch func(string) error) (account, error) {
	var k tikTokKey
	raw, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(raw, &k.tikTokApp) != nil || k.Key == "" || k.Secret == "" {
		return account{}, fail("INVALID_FILE", "Expected a TikTok desktop app JSON file with client_key and client_secret")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	verifier := oauth2.GenerateVerifier()
	var redirect string
	fmt.Fprintln(os.Stderr, "Complete TikTok sign-in in the browser within three minutes.")
	code, e := browserCode(ctx, "TikTok", "/callback/", func(uri, state string) error {
		redirect = uri
		// TikTok Desktop specifies hex SHA-256 rather than base64url for S256.
		q := url.Values{"client_key": {k.Key}, "response_type": {"code"}, "scope": {tikTokScopes}, "redirect_uri": {uri}, "state": {state}, "code_challenge_method": {"S256"}, "code_challenge": {fmt.Sprintf("%x", sha256.Sum256([]byte(verifier)))}}
		return launch("https://www.tiktok.com/v2/auth/authorize/?" + q.Encode())
	})
	if e != nil {
		return account{}, e
	}
	if e = k.exchange(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}}); e != nil {
		return account{}, e
	}
	ac, e := k.verify(name)
	if e != nil {
		return account{}, e
	}
	data, _ := json.Marshal(k)
	return s.saveAccount(ac, string(data))
}

func (k tikTokKey) verify(name string) (account, error) {
	var data struct {
		User struct {
			ID   string `json:"open_id"`
			Name string `json:"display_name"`
		}
	}
	tt := tikTok{k.OpenID, k.Access}
	if e := tt.request("user/info/?fields=open_id,display_name", nil, &data); e != nil {
		return account{}, e
	}
	if data.User.ID != k.OpenID || data.User.Name == "" {
		return account{}, fail("ACCOUNT", "Could not verify the signed-in TikTok account")
	}
	return account{Platform: "tiktok", Name: name, Channel: k.OpenID, Title: data.User.Name}, nil
}

func (s *store) connectTikTok(a account) (tikTok, error) {
	if a.Platform != "tiktok" {
		return tikTok{}, fail("ACCOUNT", "Choose a TikTok alias for this upload")
	}
	// Serialize refresh against other commands, reauthorization and account removal.
	lock, e := s.lock("account/" + a.Name)
	if e != nil {
		return tikTok{}, e
	}
	defer lock.Close()
	raw, e := keyring.Get(a.service(), a.Name)
	var k tikTokKey
	if e != nil || json.Unmarshal([]byte(raw), &k) != nil || k.Key == "" || k.Secret == "" || k.Access == "" || k.Refresh == "" {
		return tikTok{}, fail("KEYRING", "Unlock your credential store or run auth tiktok again")
	}
	if k.OpenID != a.Channel || k.OpenID == "" {
		return tikTok{}, fail("ACCOUNT", "TikTok identity differs from the saved account")
	}
	if time.Until(k.Expires) < 2*time.Minute {
		if time.Until(k.RefreshExpires) <= 0 {
			return tikTok{}, fail("AUTH", "TikTok access expired. Run auth tiktok again.")
		}
		if e = k.exchange(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {k.Refresh}}); e != nil {
			return tikTok{}, e
		}
		// A successful exchange invalidates the previous refresh token immediately.
		saved, _ := json.Marshal(k)
		if keyring.Set(a.service(), a.Name, string(saved)) != nil {
			return tikTok{}, fail("KEYRING", "Could not save the refreshed credentials. Run auth tiktok again.")
		}
	}
	if _, e = k.verify(a.Name); e != nil {
		return tikTok{}, e
	}
	return tikTok{k.OpenID, k.Access}, nil
}
