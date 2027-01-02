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

func previewFixture(t *testing.T, clip []byte) (*Server, *int) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "preview.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if s.Invite("admin", new(bytes.Buffer)) != nil || s.EnableX(make([]byte, 32)) != nil {
		t.Fatal("setup")
	}
	downloads := 0
	poster := picture(100)
	s.x.transport = xTransport(func(r *http.Request) (int, string) {
		switch r.URL.Host {
		case "api.x.com":
			if r.URL.Query().Get("ids") != "1" {
				t.Error("requested past post")
				return 400, ""
			}
			return 200, `{"data":[{"id":"1","text":"Hello world","author_id":"4","edit_history_tweet_ids":["1"],"attachments":{"media_keys":["7_2"]}}],"includes":{"users":[{"id":"4","name":"Kai & Jo","username":"kaijo","protected":false}],"media":[{"media_key":"7_2","type":"video","preview_image_url":"https://pbs.twimg.com/ext_tw_video_thumb/2/pu/img/example.jpg","variants":[{"content_type":"video/mp4","url":"https://video.twimg.com/ext_tw_video/2/test.mp4"}]}]}}`
		case "pbs.twimg.com":
			if r.Header.Get("Authorization") != "" || r.URL.Query().Get("name") != "small" {
				t.Error("unsafe thumbnail")
			}
			return 200, string(poster)
		case "video.twimg.com":
			downloads++
			return 200, string(clip)
		}
		t.Error("unexpected external request")
		return 500, ""
	})
	tx, _ := s.db.Begin()
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"likes": {"1", "2"}}}
	h, err := s.x.index(tx, "admin", &r)
	if err != nil {
		t.Fatal(err)
	}
	h.Current = map[string]string{"1": "likes"}
	for _, post := range []string{"1", "2"} {
		setState(h.row(post, ""), "expanded", "")
		row := h.row(post, "7_2")
		row.Kind = "video"
		setState(row, "review", "Check label")
	}
	if s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil || s.x.write(tx, historyKey("admin", r.Owner), h) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	return s, &downloads
}

func saveFixturePost(t *testing.T, s *Server) {
	t.Helper()
	tx, _ := s.db.Begin()
	u := &Account{Status: Status{User: "admin"}, tx: tx}
	if _, err := s.importDetails(u, "11", []string{"1"}, 1000, 500); err != nil || tx.Commit() != nil {
		t.Fatal("initial details", err)
	}
}

func restartPreviewFixture(t *testing.T, s *Server) *Server {
	t.Helper()
	var path string
	if err := s.db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { next.Close() })
	if next.EnableX(make([]byte, 32)) != nil {
		t.Fatal("restart")
	}
	return next
}

func TestTabPreview(t *testing.T) {
	s, downloads := previewFixture(t, []byte("0000ftypisom"))
	saveFixturePost(t, s)
	b := pairWithPosters(t, s, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	past, id := snap.History.Rows[0].ID, snap.History.Rows[1].ID
	b.send(uiRequest{Op: "thumbnail", ID: past}, 409, nil)
	b.send(uiRequest{Op: "prepare", Action: "preview", ID: past}, 400, nil)
	w := b.send(uiRequest{Op: "thumbnail", ID: id, Nearby: []string{past}}, 200, nil)
	if w.Header().Get("Content-Type") != "image/png" && w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("poster")
	}
	var approval struct{ Ticket string }
	b.send(uiRequest{Op: "prepare", Action: "preview", ID: id, Revision: snap.Revisions[id]}, 200, &approval)
	if *downloads != 0 {
		t.Fatal("unapproved video")
	}
	req := uiRequest{Op: "confirm", Ticket: approval.Ticket}
	w = b.send(req, 200, nil)
	if w.Header().Get("Content-Type") != "video/mp4" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("preview headers")
	}
	b.send(req, 403, nil)
	s = restartPreviewFixture(t, s)
	b = pairWithPosters(t, s, true)
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("second preview hit X"); return 500, "" })
	b.send(uiRequest{Op: "prepare", Action: "preview", ID: id, Revision: snap.Revisions[id]}, 200, &approval)
	cached := b.send(uiRequest{Op: "confirm", Ticket: approval.Ticket}, 200, nil)
	if !bytes.Equal(cached.Body.Bytes(), w.Body.Bytes()) {
		t.Fatal("cached preview changed")
	}
	b.send(uiRequest{Op: "read"}, 200, &snap)
	var view struct{ Report XUsage }
	b.send(uiRequest{Op: "usage"}, 200, &view)
	if len(view.Report.Features) != 1 || view.Report.Features[0].Feature != "Inspect links" || view.Report.ReservedCents != 3 {
		t.Fatal("incorrect breakdown")
	}
	if *downloads != 1 || snap.Pages != 1 || snap.Reserved != 3 || snap.History.Rows[1].State != "review" {
		t.Fatal("unexpected transfer, budget or decision")
	}
}

func TestNoPostersBeforeCompleteRefresh(t *testing.T) {
	s, _ := previewFixture(t, nil)
	tx, _ := s.db.Begin()
	var h historyIndex
	key := historyKey("admin", "11")
	if s.x.read(tx, key, &h) != nil {
		t.Fatal("read history")
	}
	h.Current = nil
	if s.x.write(tx, key, &h) != nil || tx.Commit() != nil {
		t.Fatal("seed historical sources only")
	}
	calls := 0
	s.x.transport = xTransport(func(*http.Request) (int, string) { calls++; return 503, "" })
	b := pairWithPosters(t, s, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	b.send(uiRequest{Op: "thumbnail", ID: h.row("1", "7_2").ID, Nearby: []string{h.row("2", "7_2").ID}}, 409, nil)
	if calls != 0 || snap.Thumbnails {
		t.Fatal("historical sources enabled automatic X reads", calls)
	}
}

func TestSourceFailureOnInitialDetails(t *testing.T) {
	for _, tc := range []struct {
		name               string
		status             int
		body               string
		expire, disconnect bool
	}{
		{"expired grant", 400, `{"error":"invalid_grant"}`, true, true},
		{"temporary token failure", 503, "", true, false},
		{"unrelated token error", 400, `{"error":"invalid_request"}`, true, false},
		{"ended without a refresh token", 401, "", false, true},
		{"forbidden", 403, "", false, false},
		{"missing", 404, "", false, false},
		{"unavailable", 200, `{"errors":[{"resource_id":"1","title":"Not Found Error"}]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := previewFixture(t, nil)
			b := pairWithPosters(t, s, true)
			if tc.expire {
				tx, _ := s.db.Begin()
				var rec xRecord
				if s.x.read(tx, "admin", &rec) != nil {
					t.Fatal("read")
				}
				rec.Token.Expires = time.Now().Add(-time.Hour)
				rec.Token.Refresh = "fixture"
				if s.x.write(tx, "admin", rec) != nil || tx.Commit() != nil {
					t.Fatal("seed")
				}
			}
			var before, after uiSnapshot
			b.send(uiRequest{Op: "read"}, 200, &before)
			id := before.History.Rows[1].ID
			calls := 0
			s.x.transport = xTransport(func(req *http.Request) (int, string) {
				calls++
				if req.URL.Host != "api.x.com" || tc.expire != (req.URL.Path == "/2/oauth2/token") {
					t.Fatal("unexpected media or endpoint request")
				}
				return tc.status, tc.body
			})
			txLookup, _ := s.db.Begin()
			u := &Account{Status: Status{User: "admin"}, tx: txLookup}
			posts, err := s.importDetails(u, "11", []string{"1"}, 1000, 500)
			if (err == nil && posts["1"].State == "public") || txLookup.Commit() != nil {
				t.Fatal("unexpected public post")
			}
			// A legacy row without saved details never triggers another network request.
			var approval struct{ Ticket string }
			b.send(uiRequest{Op: "prepare", Action: "preview", ID: id, Revision: before.Revisions[id]}, 200, &approval)
			confirm := uiRequest{Op: "confirm", Ticket: approval.Ticket}
			b.send(confirm, 409, nil)
			b.send(confirm, 403, nil)
			b.send(uiRequest{Op: "read"}, 200, &after)
			if calls != 1 || len(after.History.Rows) != len(before.History.Rows) || !after.Queued[id] || after.Revisions[id] != before.Revisions[id] {
				t.Fatal("lost history, changed decision or repeated a request")
			}
			tx, _ := s.db.Begin()
			defer tx.Rollback()
			var rec xRecord
			if s.x.read(tx, "admin", &rec) != nil || rec.Owner != "11" || (rec.Token.Access == "") != tc.disconnect || (tc.disconnect && rec.Token.Refresh != "") {
				t.Fatal("wrong connection state")
			}
		})
	}
}

func TestQueueDetails(t *testing.T) {
	s, downloads := previewFixture(t, nil)
	tx, _ := s.db.Begin()
	var r xRecord
	if s.x.read(tx, "admin", &r) != nil {
		t.Fatal("record")
	}
	h, _ := s.x.index(tx, "admin", &r)
	delete(h.Rows, "1/7_2")
	parent := h.row("1", "")
	setState(parent, "indexed", "")
	if s.x.write(tx, historyKey("admin", r.Owner), h) != nil || tx.Commit() != nil {
		t.Fatal("setup")
	}
	b := pairWithPosters(t, s, true)
	req := uiRequest{Op: "hydrate", ID: parent.ID}
	b.send(req, 200, nil)
	b.send(req, 409, nil)
	b = pairWithPosters(t, s, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	for _, row := range snap.History.Rows {
		if row.Post != "1" || row.State != "pending" {
			continue
		}
		w := b.send(uiRequest{Op: "thumbnail", ID: row.ID}, 200, nil)
		if w.Header().Get("X-Fizz-Name") != "Kai+%26+Jo" || w.Header().Get("X-Fizz-Handle") != "kaijo" {
			t.Fatal("creator was lost")
		}
		if w.Header().Get("X-Fizz-Text") != "Hello+world" {
			t.Fatal("missing post text")
		}
		b.send(uiRequest{Op: "prepare", Action: "resolve", Label: Sensitive, ID: row.ID, Revision: snap.Revisions[row.ID]}, 200, nil)
		b.send(uiRequest{Op: "read"}, 200, &snap)
		if snap.Pages != 1 || *downloads != 0 {
			t.Fatal("extra read or original download")
		}
		return
	}
	t.Fatal("no pending attachment")
}

func TestThumbnailReuse(t *testing.T) {
	s, downloads := previewFixture(t, nil)
	saveFixturePost(t, s)
	b := pairWithPosters(t, s, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	req := uiRequest{Op: "thumbnail", ID: snap.History.Rows[1].ID}
	first := b.send(req, 200, nil)
	var plain int
	if err := s.db.QueryRow("SELECT count(*) FROM x_private WHERE instr(sealed,?) OR instr(sealed,?) OR instr(sealed,?)", "kaijo", "video.twimg.com", first.Body.Bytes()).Scan(&plain); err != nil || plain != 0 {
		t.Fatal("exposed saved content", err)
	}
	s = restartPreviewFixture(t, s)
	b = pairWithPosters(t, s, true)
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("repeated network read"); return 500, "" })
	next := b.send(req, 200, nil)
	if !bytes.Equal(first.Body.Bytes(), next.Body.Bytes()) || next.Header().Get("X-Fizz-Handle") != "kaijo" || *downloads != 0 {
		t.Fatal("lost poster or creator")
	}
}

func TestSavedCardIsolation(t *testing.T) {
	s, _ := previewFixture(t, nil)
	saveFixturePost(t, s)
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("unexpected X request"); return 500, "" })
	tx, _ := s.db.Begin()
	defer tx.Rollback()
	u := &Account{Status: Status{User: "admin"}, tx: tx}
	if posts, err := s.importDetails(u, "11", []string{"1"}, 1000, 500); err != nil || posts["1"].Username != "kaijo" {
		t.Fatal("saved post", err)
	}
	if _, err := s.x.savedPost(tx, "12", "1"); err == nil {
		t.Fatal("cross-owner read")
	}
	if _, err := tx.Exec("UPDATE x_private SET sealed=zeroblob(length(sealed)) WHERE name=?", cardKey("11", "1")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.importDetails(u, "11", []string{"1"}, 1000, 500); err == nil {
		t.Fatal("accepted damaged record")
	}
}
