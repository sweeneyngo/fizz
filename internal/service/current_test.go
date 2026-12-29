package service

import (
	"bytes"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

func TestCurrentQueue(t *testing.T) {
	db := filepath.Join(t.TempDir(), "current.db")
	s, e := Open(db, false)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { s.Close() }()
	if s.EnableX(make([]byte, 32)) != nil || s.Invite("admin", new(bytes.Buffer)) != nil {
		t.Fatal("setup")
	}
	tx, _ := s.db.Begin()
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"likes": {"8", "9"}, "bookmarks": {"1", "7"}}}
	if s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	run := func(op string, success bool) Response {
		t.Helper()
		tx, _ := s.db.Begin()
		res, err := s.execute(tx, "admin", Command{Op: "x", Value: op, Confirm: true, DayLimit: 500, BudgetCents: 1000})
		if tx.Commit() != nil || (err == nil) != success {
			t.Fatal(op, err)
		}
		return res
	}
	old := run("queue", true).History
	if old.Matches != 4 {
		t.Fatal(old)
	}
	mode := "ok"
	s.x.transport = xTransport(func(req *http.Request) (int, string) {
		if req.Method != "GET" {
			t.Fatal("write")
		}
		switch req.URL.Path {
		case "/2/users/11/liked_tweets":
			if mode != "ok" {
				return 200, `{"meta":{"result_count":0}}`
			}
			if req.URL.Query().Get("pagination_token") == "" {
				return 200, `{"data":[{"id":"1"},{"id":"2"}],"meta":{"result_count":2,"next_token":"next"}}`
			}
			return 200, `{"data":[{"id":"3"},{"id":"4"}],"meta":{"result_count":2}}`
		case "/2/users/11/bookmarks":
			switch mode {
			case "fail":
				return 503, ""
			case "malformed":
				return 200, `{"meta":{}}`
			case "cycle":
				return 200, `{"data":[{"id":"5"}],"meta":{"result_count":1,"next_token":"loop"}}`
			case "restore":
				return 200, `{"data":[{"id":"9"}],"meta":{"result_count":1}}`
			}
			return 200, `{"meta":{"result_count":0}}`
		}
		t.Fatal("unexpected endpoint")
		return 500, ""
	})
	run("refresh", true)
	check := func() {
		t.Helper()
		q := run("queue", true).History
		if q.Matches != 4 || q.Likes != 4 || q.Bookmarks != 0 || q.Rows[3].Post != "1" || q.Rows[3].Sources != "likes" {
			t.Fatal("wrong current membership", q)
		}
		h := run("history", true).History
		if h.Posts != 7 || h.Bookmarks != 2 || h.Likes != 6 || h.Counts["indexed"] != 7 {
			t.Fatal("changed history", h)
		}
	}
	check()
	for _, mode = range []string{"fail", "malformed", "cycle"} {
		run("refresh", false)
		check()
	}
	mode = "empty"
	run("refresh", true)
	if run("queue", true).History.Matches != 0 || run("history", true).History.Posts != 7 {
		t.Fatal("empty feeds lost history or revived old links")
	}
	mode = "restore"
	run("refresh", true)
	s.Close()
	s, e = Open(db, false)
	if e != nil || s.EnableX(make([]byte, 32)) != nil {
		t.Fatal("restart")
	}
	q := run("queue", true).History
	if q.Matches != 1 || q.Rows[0].ID != old.Rows[0].ID || q.Rows[0].Sources != "bookmarks" {
		t.Fatal("lost identity", q)
	}
}

func TestRecentMediaFeed(t *testing.T) {
	s, _ := previewFixture(t, nil)
	b := pairWithPosters(t, s, true)
	fail := true
	calls := 0
	s.x.transport = xTransport(func(req *http.Request) (int, string) {
		calls++
		q := req.URL.Query()
		if q.Get("expansions") != "" || q.Get("tweet.fields") == "" {
			t.Fatal("expected attachment hints without paid expansions")
		}
		switch req.URL.Path {
		case "/2/users/11/liked_tweets":
			if q.Get("pagination_token") != "" {
				return 200, `{"data":[{"id":"1"}],"meta":{"result_count":1}}`
			}
			return 200, `{"data":[{"id":"4","text":"photo","attachments":{"media_keys":["3_4"]}},{"id":"5","text":"text only"},{"id":"7","text":"reply","referenced_tweets":[{"type":"replied_to","id":"3"}]},{"id":"8","text":"poll","attachments":{"poll_ids":["123"]}},{"id":"9"},{"id":"2","text":"old"}],"meta":{"result_count":6,"next_token":"older"}}`
		case "/2/users/11/bookmarks":
			if fail {
				return 503, ""
			}
			return 200, `{"meta":{"result_count":0}}`
		}
		t.Fatal("unexpected author or media lookup")
		return 500, ""
	})
	refresh := func(action string, status int) uiSnapshot {
		var a struct{ Ticket string }
		b.send(uiRequest{Op: "prepare", Action: action}, 200, &a)
		b.send(uiRequest{Op: "confirm", Ticket: a.Ticket}, status, nil)
		var snap uiSnapshot
		b.send(uiRequest{Op: "read"}, 200, &snap)
		return snap
	}
	before := refresh("refresh", 400)
	if len(before.Queued) != 1 {
		t.Fatal("partial refresh changed queue")
	}
	fail = false
	calls = 0
	// Use current post 2 as the anchor and retain older unseen post 6.
	tx, _ := s.db.Begin()
	var h historyIndex
	k := historyKey("admin", "11")
	if s.x.read(tx, k, &h) != nil {
		t.Fatal("read")
	}
	h.liveLinks("likes", []string{"2", "6", "9"})
	setState(h.row("9", ""), "no-media", "No direct attachment")
	if s.x.write(tx, k, &h) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	snap := refresh("refresh", 200)
	if calls != 2 || !snap.Refreshed.IsZero() {
		t.Fatal("scanned old page or moved full checkpoint", calls)
	}
	got := map[string]bool{}
	for _, r := range snap.History.Rows {
		if snap.Queued[r.ID] {
			got[r.Post] = true
		}
	}
	if !got["4"] || got["5"] || !got["6"] || !got["1"] {
		t.Fatal("wrong media candidates", got)
	}
	for _, check := range []uiSnapshot{snap, refresh("refresh", 200)} {
		for _, r := range check.History.Rows {
			if (r.Post == "7" || r.Post == "8" || r.Post == "9") && check.Queued[r.ID] {
				t.Fatal("repeated non-media lookup", r.Post)
			}
		}
	}
	calls = 0
	full := refresh("full", 200)
	if calls != 3 || full.Refreshed.IsZero() {
		t.Fatal("full scan skipped pages")
	}
	for _, r := range full.History.Rows {
		if r.Post == "6" && r.CurrentSources != "" {
			t.Fatal("full refresh retained removed post")
		}
	}
}
