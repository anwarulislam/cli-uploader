package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const version = "0.7.0"

type object = map[string]any
type app struct {
	root  *cobra.Command
	json  bool
	alias string
	data  any
}
type handler func(*store, []string) (any, error)

func (a *app) cmd(parent *cobra.Command, use, desc string, n int, h handler) *cobra.Command {
	c := &cobra.Command{Use: use, Short: desc, Args: cobra.ExactArgs(n), RunE: func(c *cobra.Command, args []string) error {
		if !aliasRE.MatchString(a.alias) {
			return fail("USAGE", "Use a short account alias with letters, digits, underscores or hyphens")
		}
		if c.Name() == "auth" && args[0] != "youtube" && args[0] != "facebook" && args[0] != "instagram" && args[0] != "tiktok" {
			return fail("USAGE", "Choose youtube, facebook (Pages), instagram (professional accounts) or tiktok (drafts)")
		}
		if c.Name() == "captions" && !idRE.MatchString(args[0]) {
			return fail("USAGE", "Use the 11-character YouTube video ID")
		}
		db, e := openStore()
		if e != nil {
			return e
		}
		defer db.Close()
		a.data, e = h(db, args)
		return e
	}}
	parent.AddCommand(c)
	return c
}
func (a *app) configure() {
	r := a.root
	r.PersistentFlags().BoolVar(&a.json, "json", false, "Return a single JSON result")
	r.PersistentFlags().StringVarP(&a.alias, "account", "a", "default", "Local account alias")
	r.CompletionOptions.DisableDefaultCmd = true
	var path, lang string
	var captions, online, checked bool
	var pageID, tokenFile, facebookAlias string
	auth := a.cmd(r, "auth PLATFORM", "Connect YouTube, a Facebook Page, Instagram or TikTok", 1, func(s *store, args []string) (any, error) {
		if args[0] == "tiktok" {
			if path == "" || captions || tokenFile != "" || pageID != "" || facebookAlias != "" {
				return nil, fail("USAGE", "Use auth tiktok --client-secrets FILE with a TikTok desktop app")
			}
			return s.loginTikTok(a.alias, path, browser)
		}
		if args[0] == "instagram" {
			if path != "" || captions || (facebookAlias == "" && (tokenFile == "" || !digits.MatchString(pageID))) || (facebookAlias != "" && (tokenFile != "" || pageID != "")) {
				return nil, fail("USAGE", "Use auth instagram with --page-id ID --token-file FILE or --facebook-account ALIAS")
			}
			return s.loginInstagram(a.alias, pageID, tokenFile, facebookAlias)
		}
		if facebookAlias != "" {
			return nil, fail("USAGE", "--facebook-account is for auth instagram")
		}
		if args[0] == "facebook" {
			if path != "" || captions || !digits.MatchString(pageID) || tokenFile == "" {
				return nil, fail("USAGE", "Use auth facebook --page-id ID --token-file FILE with a Page access token")
			}
			return s.loginFacebook(a.alias, pageID, tokenFile)
		}
		if path == "" || pageID != "" || tokenFile != "" {
			return nil, fail("USAGE", "Use auth youtube --client-secrets FILE [--captions]")
		}
		return s.login(a.alias, path, captions)
	})
	auth.Example = `  cli-uploader auth youtube --client-secrets client_secret.json
  cli-uploader auth tiktok --account clips --client-secrets tiktok-client.json
  cli-uploader auth facebook --account studio --page-id 123456789 --token-file page-token.txt
  cli-uploader auth instagram --account reels --page-id 123456789 --token-file instagram-token.txt
  cli-uploader auth instagram --account reels --facebook-account studio`
	auth.Flags().StringVar(&facebookAlias, "facebook-account", "", "Copy a connected Page token with Instagram permissions")
	auth.Flags().StringVar(&pageID, "page-id", "", "Numeric Facebook Page ID")
	auth.Flags().StringVar(&tokenFile, "token-file", "", "Meta access token file, or - for stdin")
	auth.Flags().StringVar(&path, "client-secrets", "", "Desktop OAuth client JSON path")
	auth.Flags().BoolVar(&captions, "captions", false, "Also request caption management access")
	accounts := &cobra.Command{Use: "accounts", Short: "Manage local account aliases"}
	r.AddCommand(accounts)
	a.cmd(accounts, "list", "List connected accounts offline", 0, func(s *store, _ []string) (any, error) { return s.accounts() })
	a.cmd(accounts, "remove ALIAS", "Forget local credentials while keeping history", 1, func(s *store, args []string) (any, error) {
		return object{"removed": args[0]}, s.remove(args[0])
	})
	d := a.cmd(r, "doctor", "Inspect local setup and optionally verify OAuth", 0, func(s *store, _ []string) (any, error) {
		list, e := s.accounts()
		if e != nil {
			return nil, e
		}
		var saved *account
		for _, ac := range list {
			if ac.Name == a.alias {
				saved = &ac
			}
		}
		if online {
			if saved == nil {
				return nil, fail("ACCOUNT", "Connect an account with auth youtube, auth facebook, auth instagram or auth tiktok first")
			}
			switch saved.Platform {
			case "tiktok":
				_, e = s.connectTikTok(*saved)
			case "instagram":
				_, e = connectInstagram(*saved)
			case "facebook":
				_, e = connectFacebook(*saved)
			default:
				_, e = connect(*saved)
			}
			if e != nil {
				return nil, e
			}
		}
		return object{"version": version, "media": "built-in", "account": saved, "ready": saved != nil, "verified": online}, nil
	})
	d.Flags().BoolVar(&online, "online", false, "Verify the connected account")
	a.cmd(r, "history", "Show up to 100 recent jobs", 0, func(s *store, _ []string) (any, error) { return s.history() })
	clear := a.cmd(r, "clear-pending FINGERPRINT", "Discard a pending session after checking Studio, Meta Business Suite, Instagram or TikTok", 1, func(s *store, args []string) (any, error) {
		if !checked {
			return nil, fail("USAGE", "Verify absence in Studio, Meta Business Suite, Instagram or TikTok first, then pass --checked-studio")
		}
		return object{"cleared": args[0]}, s.clear(args[0])
	})
	clear.Flags().BoolVar(&checked, "checked-studio", false, "Confirm video is absent from Studio, Meta Business Suite, Instagram or TikTok")
	var container bool
	status := a.cmd(r, "status VIDEO_ID", "Check processing by video ID or TikTok publish ID", 1, func(s *store, args []string) (any, error) {
		ac, e := s.get(a.alias)
		if e != nil {
			return nil, e
		}
		if ac.Platform == "instagram" {
			if !digits.MatchString(args[0]) {
				return nil, fail("USAGE", "Use a numeric Instagram media or container ID")
			}
			ig, e := connectInstagram(ac)
			if e != nil {
				return nil, e
			}
			if container {
				code, e := ig.containerStatus(args[0])
				return object{"containerId": args[0], "status": code}, e
			}
			return ig.status(args[0])
		}
		if container {
			return nil, fail("USAGE", "--container is for Instagram only")
		}
		if ac.Platform == "tiktok" {
			if !tikTokID.MatchString(args[0]) {
				return nil, fail("USAGE", "Use the TikTok publish ID from upload or history")
			}
			tt, e := s.connectTikTok(ac)
			if e != nil {
				return nil, e
			}
			return tt.status(s, args[0])
		}
		if ac.Platform == "facebook" {
			if !digits.MatchString(args[0]) {
				return nil, fail("USAGE", "Use a numeric Facebook video ID")
			}
			fb, e := connectFacebook(ac)
			if e != nil {
				return nil, e
			}
			return fb.status(args[0])
		}
		if !idRE.MatchString(args[0]) {
			return nil, fail("USAGE", "Use the 11-character YouTube video ID")
		}
		client, e := connect(ac)
		if e != nil {
			return nil, e
		}
		return (youtube{client, time.Sleep}).status(args[0])
	})
	status.Flags().BoolVar(&container, "container", false, "Check an Instagram upload container before publication")
	cc := a.cmd(r, "captions VIDEO_ID FILE", "Attach an SRT or WebVTT subtitle track on YouTube", 2, func(s *store, args []string) (any, error) {
		y, _, e := a.online(s, true)
		if e != nil {
			return nil, e
		}
		id, e := y.captions(args[0], args[1], lang)
		return object{"captionId": id, "videoId": args[0], "language": lang}, e
	})
	cc.Flags().StringVar(&lang, "language", "", "Caption language code")
	cc.MarkFlagRequired("language")
	r.AddCommand(a.uploadCommand(), a.thumbnailCommand())
	r.AddCommand(a.skillCommand())
}
func (a *app) online(s *store, subs bool) (youtube, account, error) {
	ac, e := s.get(a.alias)
	if e != nil {
		return youtube{}, ac, e
	}
	if ac.Platform != "youtube" {
		return youtube{}, ac, fail("ACCOUNT", "Choose a YouTube account for this command")
	}
	if subs && ac.Captions == 0 {
		return youtube{}, ac, fail("SCOPE", "Sign in with auth youtube --captions")
	}
	c, e := connect(ac)
	return youtube{c, time.Sleep}, ac, e
}
func (a *app) uploadCommand() *cobra.Command {
	c := &cobra.Command{Use: "upload FILE", Short: "Upload to YouTube, Facebook, Instagram or TikTok drafts", Args: cobra.ExactArgs(1)}
	c.Example = `  cli-uploader upload clip.mp4 --title "My video" --dry-run
  cli-uploader upload clip.mp4 -p facebook -a studio --title "Page draft" --dry-run
  cli-uploader upload clip.mp4 -p instagram -a reels --description "My Reel" --visibility public --dry-run
  cli-uploader upload clip.mp4 -p tiktok -a clips --dry-run
  cli-uploader upload clip.mp4 -p facebook-profile --title "Manual profile post" --dry-run`
	f := c.Flags()
	platform := f.StringP("platform", "p", "youtube", "youtube (private), facebook (Page draft), facebook-profile (manual), instagram (public Reel) or tiktok (inbox draft)")
	file := f.String("metadata", "", "Metadata JSON file")
	dry := f.Bool("dry-run", false, "Inspect offline, without modifying history")
	hash := f.String("expect-sha256", "", "Require the exact file from the preview")
	title := f.StringP("title", "t", "", "Title (optional on Instagram, unavailable for TikTok drafts)")
	description := f.String("description", "", "Video description or Instagram caption")
	visibility := f.String("visibility", "", "YouTube: private, unlisted, public. Facebook Pages: draft, public. Instagram: public only. TikTok: draft only")
	feed := f.Bool("share-to-feed", false, "Also share the Instagram Reel to the feed")
	category := f.String("category", "", "Numeric category ID (default 22)")
	schedule := f.String("schedule", "", "Future publication time, including timezone")
	caption := f.String("captions", "", "Path to .srt or .vtt captions")
	lang := f.String("language", "", "Language code for captions")
	tags := f.String("tags", "", "Comma-separated tags")
	f.String("made-for-kids", "", "Audience declaration (true or false)")
	f.String("synthetic-media", "", "Synthetic content disclosure (true or false)")
	f.String("notify-subscribers", "", "Notify subscribers (true or false, default false)")
	c.RunE = func(c *cobra.Command, args []string) error {
		if !aliasRE.MatchString(a.alias) || (*platform != "youtube" && *platform != "facebook" && *platform != "facebook-profile" && *platform != "instagram" && *platform != "tiktok") {
			return fail("USAGE", "Choose youtube, facebook, facebook-profile, instagram or tiktok and a valid alias")
		}
		if *platform != "youtube" {
			for _, name := range []string{"category", "captions", "language", "tags", "made-for-kids", "synthetic-media", "notify-subscribers"} {
				if f.Changed(name) {
					return fail("USAGE", "--"+name+" is only supported on YouTube")
				}
			}
			if *platform == "facebook-profile" && (c.Flags().Changed("account") || f.Changed("visibility") || f.Changed("schedule")) {
				return fail("USAGE", "Choose the profile and audience in Facebook. Omit --account, --visibility and --schedule.")
			}
		}
		if *platform == "tiktok" {
			for _, name := range []string{"metadata", "title", "description", "schedule", "share-to-feed"} {
				if f.Changed(name) {
					return fail("USAGE", "TikTok accepts video drafts only. Omit --"+name+" and finish editing in TikTok.")
				}
			}
			if f.Changed("visibility") && *visibility != "draft" {
				return fail("VALIDATION", "TikTok supports only --visibility draft")
			}
			v, e := inspect(args[0], *hash)
			if e != nil {
				return e
			}
			a.data, e = a.tikTokDraft(v, *dry)
			return e
		}
		m, e := readMeta(*file, *platform)
		if e != nil {
			return e
		}
		for _, v := range []struct {
			flag        string
			value, dest *string
		}{
			{"title", title, &m.Title}, {"description", description, &m.Description}, {"category", category, &m.Category}, {"schedule", schedule, &m.Schedule}, {"visibility", visibility, &m.Visibility}, {"captions", caption, &m.Captions}, {"language", lang, &m.Language},
		} {
			if f.Changed(v.flag) {
				*v.dest = *v.value
			}
		}
		if f.Changed("tags") {
			m.Tags = strings.Split(*tags, ",")
		}
		for _, name := range []string{"made-for-kids", "synthetic-media", "notify-subscribers"} {
			if !f.Changed(name) {
				continue
			}
			value, _ := f.GetString(name)
			if value != "true" && value != "false" {
				return fail("USAGE", "Use true or false for --"+name)
			}
			b, _ := strconv.ParseBool(value)
			switch name {
			case "made-for-kids":
				m.Kids = &b
			case "synthetic-media":
				m.Synthetic = &b
			default:
				m.Notify = b
			}
		}
		if f.Changed("share-to-feed") {
			if *platform != "instagram" {
				return fail("USAGE", "--share-to-feed is for Instagram only")
			}
			m.ShareToFeed = feed
		}
		switch *platform {
		case "youtube":
			e = m.validate()
		case "instagram":
			e = m.validateInstagram(*dry)
		default:
			e = m.validateFacebook(*platform)
		}
		if e != nil {
			return e
		}
		v, e := inspect(args[0], *hash)
		if e != nil {
			return e
		}
		p := plan{*platform, a.alias, v, m, *dry}
		if *platform == "instagram" {
			if e = validateReel(v); e != nil {
				return e
			}
			if *dry {
				a.data = object{"platform": p.Platform, "account": p.Account, "video": v, "dryRun": true, "metadata": object{"caption": m.reelCaption(), "visibility": "public", "shareToFeed": *m.ShareToFeed}}
				return nil
			}
		}
		if *platform == "facebook-profile" {
			a.data, e = profilePost(p, browser)
			return e
		}
		if *dry {
			a.data = p
			if *platform == "facebook" {
				a.data = facebookPreview(p)
			}
			return nil
		}
		s, e := openStore()
		if e != nil {
			return e
		}
		defer s.Close()
		if *platform == "facebook" || *platform == "instagram" {
			ac, e := s.get(a.alias)
			if e != nil {
				return e
			}
			if *platform == "instagram" {
				ig, e := connectInstagram(ac)
				if e != nil {
					return e
				}
				a.data, e = ig.publish(s, p)
				return e
			}
			fb, e := connectFacebook(ac)
			if e != nil {
				return e
			}
			a.data, e = fb.publish(s, p)
			return e
		}
		y, ac, e := a.online(s, m.Captions != "")
		if e != nil {
			return e
		}
		a.data, e = y.publish(s, ac, p)
		return e
	}
	return c
}
func execute(args []string, out, errout io.Writer) int {
	a := app{root: &cobra.Command{Use: "cli-uploader", Short: "Upload local videos to YouTube, Facebook, Instagram and TikTok", Version: version, SilenceUsage: true, SilenceErrors: true}}
	a.configure()
	a.root.SetArgs(args)
	a.root.SetOut(out)
	a.root.SetErr(errout)
	e := a.root.Execute()
	jsonMode := a.json
	if e != nil {
		for _, arg := range args {
			if arg == "--json" {
				jsonMode = true
			}
		}
	}
	enc := json.NewEncoder(out)
	if e != nil {
		var p *problem
		if !errors.As(e, &p) {
			code := "USAGE"
			var pathErr *os.PathError
			if errors.As(e, &pathErr) {
				code = "FILE"
			}
			p = &problem{code, e.Error(), nil}
		}
		if jsonMode {
			enc.Encode(object{"ok": false, "error": p})
		} else {
			fmt.Fprintln(errout, p.Code, p.Message)
			if p.Details != nil {
				json.NewEncoder(errout).Encode(p.Details)
			}
		}
		return 1
	}
	if a.data != nil {
		if jsonMode {
			enc.Encode(object{"ok": true, "data": a.data})
		} else if post, ok := a.data.(*profileResult); ok {
			fmt.Fprintln(out, post)
		} else {
			enc.SetIndent("", "  ")
			enc.Encode(a.data)
		}
	}
	return 0
}
func main() { os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr)) }
