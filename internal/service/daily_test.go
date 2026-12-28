package service

import (
	"bytes"
	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMembership(t *testing.T) {
	h := &historyIndex{Rows: map[string]*HistoryRow{}}
	h.discover("likes", []string{"1", "2", "3"})
	h.discover("bookmarks", []string{"1", "4", "5"})
	r := h.row("1", "k")
	setState(r, "review", "flag")
	setState(h.row("1", ""), "expanded", "")
	scan := func(src string, ids ...string) bool {
		a := h.beginScan(time.Now())
		for _, id := range ids {
			a.Seen[id] = true
		}
		h.discover(src, ids)
		return h.finishScan(src, a)
	}
	if scan("likes") || scan("bookmarks", "6") {
		t.Fatal("incomplete scan")
	}
	for range 2 {
		scan("likes", "2", "3")
		scan("bookmarks", "1", "4", "5", "6")
	}
	if h.inactive(r) {
		t.Fatal("still bookmarked")
	}
	for range 2 {
		scan("likes", "2", "3")
		scan("bookmarks", "4", "5", "6")
	}
	var out Response
	h.report(Command{Value: "review"}, &out)
	if !h.inactive(r) || out.History.Matches != 0 {
		t.Fatal("still active")
	}
	h.report(Command{Value: "history", Status: "inactive"}, &out)
	if out.History.Matches != 1 {
		t.Fatal("lost history")
	}
	h.discover("likes", []string{"1"})
	if h.inactive(r) || r.State != "review" {
		t.Fatal("did not restore")
	}
}
func TestDailyReads(t *testing.T)        { testFeed(t, false) }
func TestStaleContinuation(t *testing.T) { testFeed(t, true) }
func testFeed(t *testing.T, stale bool) {
	s, e := Open(filepath.Join(t.TempDir(), "daily.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.EnableX(make([]byte, 32)) != nil || s.Invite("admin", new(bytes.Buffer)) != nil {
		t.Fatal("setup")
	}
	now := time.Now()
	tx, _ := s.db.Begin()
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: now.Add(time.Hour)}, IDs: map[string][]string{"bookmarks": {"9"}}}
	if s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	calls := 0
	s.x.transport = xTransport(func(req *http.Request) (int, string) {
		calls++
		if req.Method != "GET" {
			t.Fatal("write")
		}
		switch req.URL.Path {
		case "/2/users/11/liked_tweets":
			if stale && req.URL.Query().Get("pagination_token") != "" {
				return 400, ""
			}
			if stale && calls > 6 {
				return 200, `{"data":[{"id":"8"}],"meta":{}}`
			}
			if !stale && calls == 1 {
				return 503, ""
			}
			if req.URL.Query().Get("pagination_token") == "" {
				return 200, `{"data":[{"id":"1"}],"meta":{"next_token":"next"}}`
			}
			return 200, `{"data":[{"id":"2"}],"meta":{}}`
		case "/2/users/11/bookmarks":
			return 200, `{"meta":{"result_count":0}}`
		default:
			t.Fatal("unexpected request")
		}
		return 500, ""
	})
	tick := func(delta time.Duration) {
		t.Helper()
		if _, e := s.DailyTick(now.Add(delta)); e != nil {
			t.Fatal(e)
		}
	}
	run := func(c Command) Response {
		t.Helper()
		tx, _ := s.db.Begin()
		c.Op = "x"
		res, err := s.execute(tx, "admin", c)
		if tx.Commit() != nil || err != nil {
			t.Fatal(err)
		}
		return res
	}
	tick(0)
	if calls != 0 {
		t.Fatal("opt in")
	}
	run(Command{Value: "schedule", Enabled: true, Confirm: true, BudgetCents: 24, DayLimit: 500})
	for range 4 {
		tick(0)
	}
	if stale {
		run(Command{Value: "schedule", Enabled: true, Confirm: true, BudgetCents: 200, DayLimit: 500})
		for _, delta := range []time.Duration{6 * time.Minute, 12 * time.Minute, time.Hour, 4 * time.Hour, 29 * time.Hour} {
			tick(delta)
		}
		tick(29 * time.Hour)
		if run(Command{Value: "history"}).History.Likes != 2 {
			t.Fatal("never restarted from the head")
		}
		return
	}
	if calls != 2 || !strings.Contains(run(Command{Value: "schedule"}).Message, "Retry") {
		t.Fatal(calls, run(Command{Value: "schedule"}).Message)
	}
	tick(6 * time.Minute)
	tick(12 * time.Minute)
	h := run(Command{Value: "inbox"}).History
	if h.Matches != 3 || calls != 4 {
		t.Fatal(h, calls)
	}
	next := run(Command{Value: "inbox", File: "next"}).History
	if next.Position != 2 || run(Command{Value: "inbox"}).History.Position != 2 {
		t.Fatal("resume")
	}
	tick(15 * time.Minute)
	if calls != 4 {
		t.Fatal("extra read")
	}
	tx, _ = s.db.Begin()
	_, err := s.execute(tx, "admin", Command{Op: "x", Value: "check-bookmarks", Confirm: true})
	tx.Rollback()
	if err != exhausted || calls != 4 {
		t.Fatal("diagnostic exceeded cap", err)
	}
	run(Command{Value: "schedule", Enabled: true, Confirm: true, BudgetCents: 100, DayLimit: 500})
	s.x.transport = xTransport(func(req *http.Request) (int, string) {
		calls++
		if req.Method != "GET" || req.URL.RawQuery != "" {
			t.Fatal("unexpected diagnostic")
		}
		switch req.URL.Path {
		case "/2/users/me":
			return 200, `{"data":{"id":"11"}}`
		case "/2/users/11/bookmarks":
			return 200, `{"meta":{"result_count":0}}`
		}
		t.Fatal("unexpected path")
		return 500, ""
	})
	if !strings.Contains(run(Command{Value: "check-bookmarks", Confirm: true}).Message, "0 bookmarks") || run(Command{Value: "history"}).History.Bookmarks != 1 {
		t.Fatal("diagnostic lost history")
	}
	run(Command{Value: "schedule", Disabled: true, Confirm: true})
	tick(48 * time.Hour)
	if calls != 6 {
		t.Fatal("disabled")
	}
}
