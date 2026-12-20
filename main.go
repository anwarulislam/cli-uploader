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

const version = "0.4.0"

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
		if c.Name() == "auth" && args[0] != "youtube" {
			return fail("USAGE", "Supported platform: youtube")
		}
		if c.Name() == "status" || c.Name() == "captions" {
			if !idRE.MatchString(args[0]) {
				return fail("USAGE", "Use the 11-character video ID")
			}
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
	r.PersistentFlags().StringVarP(&a.alias, "account", "a", "default", "Local channel alias")
	r.CompletionOptions.DisableDefaultCmd = true
	var path, lang string
	var captions, online, checked bool
	auth := a.cmd(r, "auth youtube", "Sign in with a Google Desktop OAuth client", 1, func(s *store, _ []string) (any, error) { return s.login(a.alias, path, captions) })
	auth.Flags().StringVar(&path, "client-secrets", "", "Desktop OAuth client JSON path")
	auth.MarkFlagRequired("client-secrets")
	auth.Flags().BoolVar(&captions, "captions", false, "Also request caption management access")
	accounts := &cobra.Command{Use: "accounts", Short: "Manage local channel aliases"}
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
				return nil, fail("ACCOUNT", "Sign in with cli-uploader auth youtube first")
			}
			if _, e = connect(*saved); e != nil {
				return nil, e
			}
		}
		return object{"version": version, "media": "built-in", "account": saved, "ready": saved != nil, "verified": online}, nil
	})
	d.Flags().BoolVar(&online, "online", false, "Verify the signed-in channel with Google")
	a.cmd(r, "history", "Show up to 100 recent jobs", 0, func(s *store, _ []string) (any, error) { return s.history() })
	clear := a.cmd(r, "clear-pending FINGERPRINT", "Discard a pending session after checking Studio", 1, func(s *store, args []string) (any, error) {
		if !checked {
			return nil, fail("USAGE", "Verify absence in Studio first, then pass --checked-studio")
		}
		return object{"cleared": args[0]}, s.clear(args[0])
	})
	clear.Flags().BoolVar(&checked, "checked-studio", false, "Confirm video is absent from Studio")
	a.cmd(r, "status VIDEO_ID", "Check processing and visibility", 1, func(s *store, args []string) (any, error) {
		y, _, e := a.online(s, false)
		if e != nil {
			return nil, e
		}
		return y.status(args[0])
	})
	cc := a.cmd(r, "captions VIDEO_ID FILE", "Attach an SRT or WebVTT subtitle track", 2, func(s *store, args []string) (any, error) {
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
	if subs && ac.Captions == 0 {
		return youtube{}, ac, fail("SCOPE", "Sign in with auth youtube --captions")
	}
	c, e := connect(ac)
	return youtube{c, time.Sleep}, ac, e
}
func (a *app) uploadCommand() *cobra.Command {
	c := &cobra.Command{Use: "upload FILE", Short: "Upload or resume a video, private by default", Args: cobra.ExactArgs(1)}
	f := c.Flags()
	platform := f.StringP("platform", "p", "youtube", "Publishing destination")
	file := f.String("metadata", "", "Metadata JSON file")
	dry := f.Bool("dry-run", false, "Inspect offline, without modifying history")
	hash := f.String("expect-sha256", "", "Require the exact file from the preview")
	title := f.StringP("title", "t", "", "Title (required here or in metadata)")
	description := f.String("description", "", "Video description")
	visibility := f.String("visibility", "", "private (default), unlisted or public")
	category := f.String("category", "", "Numeric category ID (default 22)")
	schedule := f.String("schedule", "", "Future publication time, including timezone")
	caption := f.String("captions", "", "Path to .srt or .vtt captions")
	lang := f.String("language", "", "Language code for captions")
	tags := f.String("tags", "", "Comma-separated tags")
	f.String("made-for-kids", "", "Audience declaration (true or false)")
	f.String("synthetic-media", "", "Synthetic content disclosure (true or false)")
	f.String("notify-subscribers", "", "Notify subscribers (true or false, default false)")
	c.RunE = func(c *cobra.Command, args []string) error {
		if !aliasRE.MatchString(a.alias) || *platform != "youtube" {
			return fail("USAGE", "Choose youtube and a valid account alias")
		}
		m, e := readMeta(*file)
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
		if e = m.validate(); e != nil {
			return e
		}
		v, e := inspect(args[0], *hash)
		if e != nil {
			return e
		}
		p := plan{*platform, a.alias, v, m, *dry}
		if *dry {
			a.data = p
			return nil
		}
		s, e := openStore()
		if e != nil {
			return e
		}
		defer s.Close()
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
	a := app{root: &cobra.Command{Use: "cli-uploader", Short: "Upload and schedule local videos on YouTube", Version: version, SilenceUsage: true, SilenceErrors: true}}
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
		} else {
			enc.SetIndent("", "  ")
			enc.Encode(a.data)
		}
	}
	return 0
}
func main() { os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr)) }
