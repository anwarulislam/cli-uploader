package main

import (
	"context"
	"fmt"
	"github.com/zalando/go-keyring"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestConsent(t *testing.T) {
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("code") != "mock" || r.FormValue("code_verifier") == "" {
			t.Error("missing PKCE verifier")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":"abc","refresh_token":"xyz","token_type":"Bearer","scope":"%supload %sreadonly"}`, scopePrefix, scopePrefix)
	}))
	defer token.Close()
	for _, deny := range []bool{true, false} {
		cfg := credential{ID: "test", Secret: "test"}.config(false)
		cfg.Endpoint.TokenURL = token.URL
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		tok, e := consent(ctx, &cfg, func(u string) error {
			parsed, _ := url.Parse(u)
			q := parsed.Query()
			if q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" || !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
				t.Fatal("bad auth request")
			}
			for _, state := range []string{"incorrect", q.Get("state")} {
				dest := q.Get("redirect_uri") + "?state=" + state
				if !deny {
					dest += "&code=mock"
				}
				r, e := http.Get(dest)
				if e != nil {
					return e
				}
				r.Body.Close()
				if state == "incorrect" && r.StatusCode != 400 {
					t.Fatal("accepted wrong state")
				}
			}
			return nil
		})
		cancel()
		if deny {
			checkCode(t, e, "DENIED")
		} else if e != nil || tok.RefreshToken != "xyz" {
			t.Fatal(e)
		}
	}
}
func TestAccountRemoval(t *testing.T) {
	keyring.MockInit()
	s := testDB(t)
	if _, e := s.Exec("INSERT INTO accounts(name,channelId,title,captions) VALUES('a','ch','test',0)"); e != nil {
		t.Fatal(e)
	}
	if e := keyring.Set(service, "a", "test"); e != nil {
		t.Fatal(e)
	}
	if e := s.remove("a"); e != nil {
		t.Fatal(e)
	}
	if _, e := keyring.Get(service, "a"); e == nil {
		t.Fatal("secret retained")
	}
	_, e := s.get("a")
	checkCode(t, e, "ACCOUNT")
}
