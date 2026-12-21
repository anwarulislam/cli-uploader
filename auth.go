package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"
)

const service = "cli-uploader.youtube"
const api = "https://www.googleapis.com/youtube/v3/"
const scopePrefix = "https://www.googleapis.com/auth/youtube."

type credential struct {
	ID      string `json:"client_id"`
	Secret  string `json:"client_secret"`
	Refresh string `json:"refresh_token"`
}

func (c credential) config(captions bool) oauth2.Config {
	scopes := []string{scopePrefix + "upload", scopePrefix + "readonly"}
	if captions {
		scopes = append(scopes, scopePrefix+"force-ssl")
	}
	return oauth2.Config{ClientID: c.ID, ClientSecret: c.Secret, Scopes: scopes,
		Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}}
}
func browser(url string) error {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "darwin":
		name = "/usr/bin/open"
	case "windows":
		name = "rundll32.exe"
		args = []string{"url.dll,FileProtocolHandler", url}
	}
	cmd := exec.Command(name, args...)
	if e := cmd.Start(); e != nil {
		return fail("AUTH", "Could not open the system browser")
	}
	go cmd.Wait()
	return nil
}
func browserCode(ctx context.Context, provider, path string, launch func(string, string) error) (string, error) {
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return "", e
	}
	redirect := "http://" + listener.Addr().String() + path
	state := rand.Text()
	code := make(chan string, 1)
	server := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != path || q.Get("state") != state {
			http.Error(w, "Invalid callback", 400)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintln(w, "Return to cli-uploader for the result. You can close this tab.")
		select {
		case code <- q.Get("code"):
		default:
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	if e = launch(redirect, state); e != nil {
		return "", e
	}
	select {
	case value := <-code:
		if value == "" {
			return "", fail("DENIED", provider+" sign-in was cancelled")
		}
		return value, nil
	case <-ctx.Done():
		return "", fail("TIMEOUT", provider+" sign-in timed out")
	}
}

func consent(ctx context.Context, cfg *oauth2.Config, launch func(string) error) (*oauth2.Token, error) {
	verifier := oauth2.GenerateVerifier()
	value, e := browserCode(ctx, "Google", "/callback", func(redirect, state string) error {
		cfg.RedirectURL = redirect
		return launch(cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"), oauth2.S256ChallengeOption(verifier)))
	})
	if e != nil {
		return nil, e
	}
	tok, e := cfg.Exchange(ctx, value, oauth2.VerifierOption(verifier))
	if e != nil {
		return nil, fail("AUTH", "Token exchange failed. Check the Desktop OAuth client.")
	}
	scopes, _ := tok.Extra("scope").(string)
	for _, s := range cfg.Scopes {
		if !slices.Contains(strings.Fields(scopes), s) || tok.RefreshToken == "" {
			return nil, fail("SCOPE", "Allow all requested scopes and offline access")
		}
	}
	return tok, nil
}
func client(ctx context.Context, cfg oauth2.Config, tok *oauth2.Token) *http.Client {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: 30 * time.Second})
	return &http.Client{Transport: &oauth2.Transport{Source: cfg.TokenSource(ctx, tok)}, Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func channelInfo(c *http.Client) (account, error) {
	var data struct {
		Items []struct {
			ID      string
			Snippet struct{ Title string }
		}
	}
	if e := getJSON(c, api+"channels?part=snippet&mine=true", &data); e != nil {
		return account{}, e
	}
	if len(data.Items) != 1 || data.Items[0].ID == "" {
		return account{}, fail("CHANNEL", "Select one channel in Google sign-in")
	}
	ch := data.Items[0]
	return account{Platform: "youtube", Channel: ch.ID, Title: ch.Snippet.Title}, nil
}
func getJSON(c *http.Client, url string, dst any) error {
	r, e := c.Get(url)
	if e != nil {
		return fail("NETWORK", "YouTube request failed. Check connectivity and OAuth authorization.")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return apiError(r)
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(dst) != nil {
		return fail("YOUTUBE", "Unreadable response")
	}
	return nil
}
func apiError(r *http.Response) error {
	var body struct {
		Error struct{ Errors []struct{ Reason string } }
	}
	json.NewDecoder(io.LimitReader(r.Body, 65536)).Decode(&body)
	msg := fmt.Sprintf("YouTube returned HTTP %d", r.StatusCode)
	if len(body.Error.Errors) > 0 && aliasRE.MatchString(body.Error.Errors[0].Reason) {
		msg += " (" + body.Error.Errors[0].Reason + ")"
	}
	return fail("YOUTUBE", msg)
}
func (s *store) login(name, path string, captions bool) (any, error) {
	var desktop struct{ Installed credential }
	raw, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(raw, &desktop) != nil || desktop.Installed.ID == "" || desktop.Installed.Secret == "" {
		return nil, fail("INVALID_FILE", "Expected Google Desktop OAuth client JSON")
	}
	keys := desktop.Installed
	cfg := keys.config(captions)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	fmt.Fprintln(os.Stderr, "Complete Google sign-in in the browser within three minutes.")
	token, e := consent(ctx, &cfg, browser)
	if e != nil {
		return nil, e
	}
	a, e := channelInfo(client(ctx, cfg, token))
	if e != nil {
		return nil, e
	}
	a.Name = name
	if captions {
		a.Captions = 1
	}
	keys.Refresh = token.RefreshToken
	value, _ := json.Marshal(keys)
	return s.saveAccount(a, string(value))
}

func (a account) service() string {
	if a.Platform == "facebook" || a.Platform == "instagram" || a.Platform == "tiktok" {
		return "cli-uploader." + a.Platform
	}
	return service
}

func (s *store) saveAccount(a account, value string) (account, error) {
	lock, e := s.lock("account/" + a.Name)
	if e != nil {
		return account{}, e
	}
	defer lock.Close()
	found, e := s.accounts()
	if e != nil {
		return account{}, e
	}
	for _, old := range found {
		if old.Name == a.Name && (old.Platform != a.Platform || old.Channel != a.Channel) {
			return account{}, fail("ACCOUNT", "Choose a new alias for this destination")
		}
	}
	if keyring.Set(a.service(), a.Name, value) != nil {
		return account{}, fail("KEYRING", "Enable your OS credential store before signing in")
	}
	_, e = s.Exec("INSERT OR REPLACE INTO accounts(name,channelId,title,captions,platform) VALUES(?,?,?,?,?)", a.Name, a.Channel, a.Title, a.Captions, a.Platform)
	return a, e
}
func connect(a account) (*http.Client, error) {
	if a.Platform != "youtube" {
		return nil, fail("ACCOUNT", "Choose a YouTube account for this command")
	}
	value, e := keyring.Get(service, a.Name)
	var k credential
	if e != nil || json.Unmarshal([]byte(value), &k) != nil || k.Refresh == "" {
		return nil, fail("KEYRING", "Unlock the OS credential store or authenticate this account again")
	}
	c := client(context.Background(), k.config(a.Captions == 1), &oauth2.Token{RefreshToken: k.Refresh})
	live, e := channelInfo(c)
	if e != nil {
		return nil, e
	}
	if live.Channel != a.Channel {
		return nil, fail("ACCOUNT", "Signed-in channel differs from the saved channel")
	}
	return c, nil
}
func (s *store) remove(name string) error {
	lock, e := s.lock("account/" + name)
	if e != nil {
		return e
	}
	defer lock.Close()
	a, e := s.get(name)
	if e != nil {
		return e
	}
	if e := keyring.Delete(a.service(), name); e != nil && !errors.Is(e, keyring.ErrNotFound) {
		return fail("KEYRING", "Could not delete saved credential")
	}
	_, e = s.Exec("DELETE FROM accounts WHERE name=?", name)
	return e
}
