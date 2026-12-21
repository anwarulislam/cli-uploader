package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"
)

type account struct {
	Platform string `json:"platform"`
	Name     string `json:"name"`
	Channel  string `json:"channelId"`
	Title    string `json:"title"`
	Captions int    `json:"captions"`
}
type store struct {
	*sql.DB
	dir string
}

func openStore() (*store, error) {
	dir := os.Getenv("CLI_UPLOADER_HOME")
	if dir == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return nil, e
		}
		dir = filepath.Join(home, ".local", "share", "cli-uploader")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "state.sqlite")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	f.Close()
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	if _, e = db.Exec("PRAGMA busy_timeout=5000"); e == nil {
		e = initSchema(db)
	}
	if e != nil {
		db.Close()
		return nil, e
	}
	return &store{db, dir}, nil
}

func initSchema(db *sql.DB) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	_, e = tx.Exec(`
 CREATE TABLE IF NOT EXISTS accounts(name TEXT PRIMARY KEY,channelId TEXT,title TEXT,captions INTEGER,platform TEXT NOT NULL DEFAULT 'youtube');
 CREATE TABLE IF NOT EXISTS jobs(key TEXT PRIMARY KEY,account TEXT,title TEXT,params TEXT,session TEXT,videoId TEXT,pid INTEGER,updated TEXT DEFAULT CURRENT_TIMESTAMP);`)
	if e != nil {
		return e
	}
	// Accounts created before multi-platform support all belong to YouTube.
	var exists bool
	if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('accounts') WHERE name='platform')").Scan(&exists); e != nil {
		return e
	}
	if !exists {
		if _, e = tx.Exec("ALTER TABLE accounts ADD COLUMN platform TEXT NOT NULL DEFAULT 'youtube'"); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *store) accounts() ([]account, error) {
	rows, e := s.Query("SELECT name,channelId,title,captions,platform FROM accounts ORDER BY name")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []account{}
	for rows.Next() {
		var v account
		if e = rows.Scan(&v.Name, &v.Channel, &v.Title, &v.Captions, &v.Platform); e != nil {
			return nil, e
		}
		a = append(a, v)
	}
	return a, rows.Err()
}
func (s *store) get(name string) (account, error) {
	var a account
	e := s.QueryRow("SELECT name,channelId,title,captions,platform FROM accounts WHERE name=?", name).Scan(&a.Name, &a.Channel, &a.Title, &a.Captions, &a.Platform)
	if errors.Is(e, sql.ErrNoRows) {
		return a, fail("ACCOUNT", "No account for this alias. Run auth youtube, auth facebook, auth instagram or auth tiktok first.")
	}
	return a, e
}
func (s *store) history() ([]map[string]any, error) {
	rows, e := s.Query(`SELECT account,title,key,
        CASE WHEN key LIKE 'tiktok/%' THEN COALESCE(videoId,session) ELSE videoId END,updated,
        CASE WHEN videoId IS NOT NULL THEN 'uploaded' WHEN session IS NOT NULL THEN 'pending' ELSE 'not_started' END
        FROM jobs ORDER BY updated DESC LIMIT 100`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var a, t, k, u, phase string
		var id *string
		if e = rows.Scan(&a, &t, &k, &id, &u, &phase); e != nil {
			return nil, e
		}
		row := object{"platform": strings.SplitN(k, "/", 2)[0], "account": a, "title": t, "fingerprint": k, "updated": u, "state": phase}
		if row["platform"] == "tiktok" {
			row["publishId"] = id
		} else {
			row["videoId"] = id
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
func (s *store) lock(key string) (*flock.Flock, error) {
	lock := flock.New(filepath.Join(s.dir, fmt.Sprintf("%x.lock", sha256.Sum256([]byte(key)))))
	ok, e := lock.TryLock()
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, fail("BUSY", "This file is already uploading to this destination")
	}
	return lock, nil
}

type job struct {
	s            *store
	key, session string
	lock         *flock.Flock
}

func (s *store) acquire(p plan, channel string) (*job, error) {
	key := p.Platform + "/" + channel + "/" + p.Video.SHA
	lock, e := s.lock(key)
	if e != nil {
		return nil, e
	}
	keep := false
	defer func() {
		if !keep {
			lock.Close()
		}
	}()
	var saved string
	var id, url sql.NullString
	e = s.QueryRow("SELECT params,session,videoId FROM jobs WHERE key=?", key).Scan(&saved, &url, &id)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	if id.Valid {
		if p.Platform == "tiktok" {
			return nil, &problem{"DUPLICATE", "Already sent to TikTok. Check status and the TikTok inbox before posting.", object{"publishId": id.String}}
		}
		if p.Platform == "instagram" {
			return nil, &problem{"DUPLICATE", "Already published to this Instagram account. Use status with the media ID for the permalink.", object{"videoId": id.String}}
		}
		link := "https://youtu.be/" + id.String
		if p.Platform == "facebook" {
			link = facebookURL(id.String)
		}
		return nil, &problem{"DUPLICATE", "Already uploaded to this destination", map[string]string{"videoId": id.String, "url": link}}
	}
	m := p.Meta
	m.Captions = ""
	m.Language = ""
	params, e := json.Marshal(m)
	if e != nil {
		return nil, e
	}
	if url.Valid {
		var prior metadata
		if json.Unmarshal([]byte(saved), &prior) != nil {
			return nil, fail("CONFLICT", "Unreadable pending metadata")
		}
		normalized, _ := json.Marshal(prior)
		if string(normalized) != string(params) {
			return nil, fail("CONFLICT", "Use the pending session's original metadata")
		}
	}
	_, e = s.Exec("INSERT OR REPLACE INTO jobs(key,account,title,params,session) VALUES(?,?,?,?,?)", key, p.Account, m.Title, string(params), url)
	if e != nil {
		return nil, e
	}
	keep = true
	return &job{s, key, url.String, lock}, nil
}
func (j *job) save(url string) error {
	_, e := j.s.Exec("UPDATE jobs SET session=?,updated=CURRENT_TIMESTAMP WHERE key=?", url, j.key)
	return e
}
func (j *job) complete(id string) error {
	_, e := j.s.Exec("UPDATE jobs SET session=NULL,videoId=?,updated=CURRENT_TIMESTAMP WHERE key=?", id, j.key)
	return e
}
func (s *store) clear(key string) error {
	lock, e := s.lock(key)
	if e != nil {
		return e
	}
	defer lock.Close()
	r, e := s.Exec("DELETE FROM jobs WHERE key=? AND videoId IS NULL", key)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return fail("NOT_PENDING", "No pending upload for this fingerprint")
	}
	return nil
}
