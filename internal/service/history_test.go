package service

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

func TestArchive(t *testing.T) {
	db := filepath.Join(t.TempDir(), "history.db")
	fail := true
	calls := 0
	open := func() *Server {
		s, e := Open(db, false)
		if e != nil || s.EnableX(make([]byte, 32)) != nil {
			t.Fatal(e)
		}
		s.x.transport = xTransport(func(r *http.Request) (int, string) {
			calls++
			if r.URL.Query().Get("pagination_token") == "" {
				return 200, `{"data":[{"id":"3"},{"id":"2"}],"meta":{}}`
			}
			if r.URL.Query().Get("pagination_token") != "old" || r.URL.Query().Get("max_results") != "100" || r.URL.Path != "/2/users/11/liked_tweets" {
				t.Fatal("wrong page")
			}
			if fail {
				return 503, ""
			}
			return 200, `{"data":[{"id":"3"},{"id":"2"}],"meta":{}}`
		})
		return s
	}
	s := open()
	defer func() { s.Close() }()
	if s.Invite("admin", new(bytes.Buffer)) != nil {
		t.Fatal("admin")
	}
	tx, _ := s.db.Begin()
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"likes": {"1"}, "bookmarks": {"2"}}, Next: map[string]string{"likes": "old", "bookmarks": "other"}}
	if s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	run := func(c Command, ok bool) Response {
		t.Helper()
		c.Op = "x"
		tx, _ := s.db.Begin()
		out, e := s.execute(tx, "admin", c)
		if tx.Commit() != nil || (e == nil) != ok {
			t.Fatal(c.Value, e)
		}
		return out
	}
	page := Command{Value: "backfill", Source: "likes", BudgetCents: 200}
	run(page, false)
	page.Confirm = true
	run(page, false)
	s.Close()
	s = open()
	fail = false
	page.BudgetCents = 53
	run(page, false)
	page.BudgetCents = 200
	run(page, true)
	run(page, true)
	result := run(Command{Value: "history"}, true).History
	if calls != 2 || result.Posts != 3 || result.Likes != 3 || result.Bookmarks != 1 || result.More["likes"] || !result.More["bookmarks"] {
		t.Fatal(calls, result)
	}
	page.Restart = true
	run(page, true)
	if calls != 3 || run(Command{Value: "history"}, true).History.Posts != 3 {
		t.Fatal("restart")
	}
	id := result.Rows[0].ID
	run(Command{Value: "skip", ID: id, Confirm: true}, true)
	s.Close()
	s = open()
	if run(Command{Value: "queue"}, true).History.Matches != 2 {
		t.Fatal("skip")
	}
	run(Command{Value: "reopen", ID: id, Confirm: true}, true)
	if len(run(Command{Value: "detail", ID: id}, true).History.Rows[0].Events) != 3 {
		t.Fatal("events lost")
	}
	tx, _ = s.db.Begin()
	r.Owner = "12"
	r.IDs = nil
	r.Next = nil
	if s.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
		t.Fatal("switch")
	}
	if run(Command{Value: "history"}, true).History.Posts != 0 {
		t.Fatal("other account history leaked")
	}
}
func TestHistoryOutcomes(t *testing.T) {
	h := &historyIndex{Rows: map[string]*HistoryRow{}}
	h.discover("likes", []string{"1", "2", "3", "4"})
	h.observe(map[string]contracts.XPost{
		"1": {State: "public", Files: []contracts.XAttachment{{Key: "3_1"}, {Key: "3_2"}}},
		"2": {State: "restricted"}, "3": {State: "no-media"}, "4": {State: "unknown"},
	})
	setState(h.Rows["1/3_1"], "review", "uncertain")
	h.discover("bookmarks", []string{"1"})
	var out Response
	h.report(Command{}, &out)
	if out.History.Posts != 4 || out.History.Matches != 5 || out.History.Counts["failed"] != 1 || out.History.Counts["review"] != 1 || out.History.Counts["pending"] != 1 || out.History.Counts["restricted"] != 1 || out.History.Counts["no-media"] != 1 {
		t.Fatal(out.Message)
	}
	if h.Rows["1/3_1"].Sources != "likes+bookmarks" {
		t.Fatal("source merge")
	}
}

// A selected attachment is processed independently. Direct uploads must
// never list, create or modify an album, including on retry.
func TestLibraryApproval(t *testing.T) {
	t.Run("direct label", func(t *testing.T) { libraryApproval(t, true) })
	t.Run("after assessment", func(t *testing.T) { libraryApproval(t, false) })
}
func libraryApproval(t *testing.T, direct bool) {
	s, e := Open(filepath.Join(t.TempDir(), "library.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	key := make([]byte, 32)
	if s.Invite("admin", new(bytes.Buffer)) != nil || s.EnableX(key) != nil || s.EnablePersonal(key) != nil {
		t.Fatal("init")
	}
	s.UseClassifier(testRisk(.5))
	pic := picture(100)
	digest := sha1.Sum(pic)
	uploads, downloads, lookups := 0, 0, 0
	tagged, fail := false, true
	s.x.transport = xTransport(func(r *http.Request) (int, string) {
		if r.URL.Host == "pbs.twimg.com" {
			downloads++
			return 200, string(pic)
		}
		lookups++
		if r.URL.Path != "/2/tweets" || r.URL.Query().Get("ids") != "1" {
			t.Fatal("unexpected query")
		}
		return 200, `{"data":[{"id":"1","author_id":"4","edit_history_tweet_ids":["1"],"attachments":{"media_keys":["3_7"]}}],"includes":{"users":[{"id":"4","protected":false}],"media":[{"media_key":"3_7","type":"photo","url":"https://pbs.twimg.com/media/example.png"}]}}`
	})
	s.personalTransport = xTransport(func(r *http.Request) (int, string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/server/version":
			return 200, `{"major":4}`
		case "GET /api/users/me":
			return 200, `{"id":"owner"}`
		case "GET /api/api-keys/me":
			return 200, `{"permissions":["user.read","album.read","album.create","albumAsset.create","asset.read","asset.upload","tag.read","tag.asset","tag.create"]}`
		case "POST /api/assets":
			uploads++
			return 201, `{"id":"new","status":"created"}`
		case "GET /api/assets/new":
			tags := "[]"
			if tagged {
				tags = `[{"value":"NSFW","id":"nsfw"}]`
			}
			return 200, `{"tags":` + tags + `,"id":"new","ownerId":"owner","type":"IMAGE","checksum":"` + base64.StdEncoding.EncodeToString(digest[:]) + `","isTrashed":false,"isOffline":false}`
		case "GET /api/tags":
			return 200, `[{"id":"nsfw","value":"NSFW"}]`
		case "PUT /api/tags/nsfw/assets":
			if fail {
				return 503, ""
			}
			tagged = true
			return 200, `[{"id":"new","success":true}]`
		}
		t.Fatal("unexpected request", r.URL.Path)
		return 500, ""
	})
	tx, _ := s.db.Begin()
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"likes": {"1"}}}
	if s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil {
		t.Fatal("seed")
	}
	var u Account
	var raw []byte
	if tx.QueryRow("SELECT data FROM users WHERE name='admin'").Scan(&raw) != nil || json.Unmarshal(raw, &u) != nil {
		t.Fatal("read")
	}
	u.PersonalSeal = s.personalVault.Seal("admin", personalPurpose, personalRecord{Connection: contracts.Personal{Origin: "https://test.invalid", Key: "mock", Owner: "owner", Album: "test"}, Tagging: true})
	raw, _ = json.Marshal(u)
	if _, e := tx.Exec("UPDATE users SET data=? WHERE name='admin'", raw); e != nil || tx.Commit() != nil {
		t.Fatal("account")
	}
	run := func(c Command, ok bool) Response {
		t.Helper()
		if c.Op == "" {
			c.Op = "x"
		}
		tx, _ := s.db.Begin()
		out, e := s.execute(tx, "admin", c)
		if tx.Commit() != nil || (e == nil) != ok {
			t.Fatal(c.Value, e)
		}
		return out
	}
	run(Command{Value: "inspect", Confirm: true}, true)
	id := run(Command{Value: "queue"}, true).History.Rows[0].ID
	run(Command{Value: "import", ID: id}, false)
	if downloads != 0 {
		t.Fatal("early download")
	}
	if !direct {
		run(Command{Value: "assess", ID: id, Confirm: true}, true)
		if uploads != 0 || run(Command{Value: "review"}, true).History.Matches != 1 {
			t.Fatal("early upload")
		}
	} else {
		fail = false
	}
	tab := pairTestTab(t, s)
	var snap uiSnapshot
	tab.send(uiRequest{Op: "read"}, 200, &snap)
	var approval struct{ Ticket string }
	before := downloads
	tab.send(uiRequest{Op: "prepare", ID: id, Action: "resolve", Label: Sensitive, Revision: snap.Revisions[id]}, 200, &approval)
	if downloads != before || uploads != 0 {
		t.Fatal("transfer during preparation")
	}
	if direct {
		var saved struct{ Message string }
		tab.send(uiRequest{Op: "confirm", Ticket: approval.Ticket}, 200, &saved)
		if lookups != 1 || uploads != 1 || downloads != 1 || !tagged || saved.Message != "Saved to Immich as NSFW." {
			t.Fatal("direct import", uploads, downloads, tagged, saved)
		}
		tab.send(uiRequest{Op: "confirm", Ticket: approval.Ticket}, 403, nil)
		return
	}
	tab.send(uiRequest{Op: "confirm", Ticket: approval.Ticket}, 400, nil)
	tab.send(uiRequest{Op: "confirm", Ticket: approval.Ticket}, 403, nil)
	if lookups != 1 || downloads != 1 || uploads != 1 || tagged {
		t.Fatal("expected tag failure")
	}
	run(Command{Op: "personal", Value: "x-reconcile", Confirm: true}, true)
	fail = false
	run(Command{Value: "retry", ID: id, Confirm: true}, true)
	run(Command{Value: "retry", ID: id, Confirm: true}, false)
	row := run(Command{Value: "detail", ID: id}, true).History.Rows[0]
	if lookups != 2 || downloads != 1 || uploads != 1 || !tagged || row.State != "imported" || row.Destination != "library" || row.Attempts != 3 || len(row.Events) < 4 {
		t.Fatal(row)
	}
	tx, _ = s.db.Begin()
	if s.x.read(tx, "admin", &r) != nil {
		t.Fatal("read")
	}
	r.Budget.ReservedCents = 120
	r.Pages = 11
	if s.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
		t.Fatal("save")
	}
	check := Command{Op: "personal", Value: "x-reconcile", Confirm: true}
	run(check, false)
	check.BudgetCents = 200
	check.DayLimit = 20
	run(check, true)

}

func TestEmptyRefreshAndFolders(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "folders.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.EnableX(make([]byte, 32)) != nil || s.Invite("admin", new(bytes.Buffer)) != nil {
		t.Fatal("init")
	}
	s.x.transport = xTransport(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/2/users/11/bookmarks":
			return 200, `{"meta":{"result_count":0}}`
		case "/2/users/11/bookmarks/folders":
			return 200, `{"data":[{"id":"456","name":"private"}],"meta":{"result_count":1}}`
		case "/2/users/11/bookmarks/folders/456":
			return 200, `{"data":[{"id":"1"},{"id":"2"}],"meta":{"result_count":2}}`
		}
		t.Fatal("unknown route")
		return 500, ""
	})
	tx, _ := s.db.Begin()
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"bookmarks": {"1"}}}
	if s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil {
		t.Fatal("seed")
	}
	for i, src := range []string{"bookmarks", "folders", "folders"} {
		if _, e := s.execute(tx, "admin", Command{Op: "x", Value: "backfill", Source: src, Confirm: true, Restart: i == 0}); e != nil {
			t.Fatal(e)
		}
	}
	out, e := s.execute(tx, "admin", Command{Op: "x", Value: "history"})
	if e != nil || out.History.Bookmarks != 2 || out.History.More["folders"] || !strings.Contains(out.Message, "coverage uncertain") {
		t.Fatal(e, out.Message)
	}
	tx.Rollback()
}
