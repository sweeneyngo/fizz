package service

import (
	"bytes"
	"encoding/json"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

type testTab struct {
	s   *Server
	t   *testing.T
	key string
}

func (b *testTab) send(body any, code int, target any) *httptest.ResponseRecorder {
	b.t.Helper()
	data, _ := json.Marshal(body)
	r := httptest.NewRequest("POST", origin+"/ui/api", bytes.NewReader(data))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", origin)
	r.Header.Set("X-Fizz-Tab", b.key)
	w := httptest.NewRecorder()
	b.s.ServeHTTP(w, r)
	if w.Code != code || target != nil && json.Unmarshal(w.Body.Bytes(), target) != nil {
		b.t.Fatalf("expected %d, got %d", code, w.Code)
	}
	return w
}
func pairTestTab(t *testing.T, s *Server) *testTab { return pairWithPosters(t, s, false) }
func pairWithPosters(t *testing.T, s *Server, thumbs bool) *testTab {
	t.Helper()
	b := &testTab{s, t, ""}
	var pair struct{ Key, Code string }
	b.send(uiRequest{Op: "pair"}, 200, &pair)
	b.key = pair.Key
	b.send(uiRequest{Op: "read"}, 401, nil)
	session := token()
	if _, e := s.db.Exec("UPDATE users SET session=?,expires=? WHERE name='admin'", digest(session), time.Now().Unix()+500); e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(Command{Op: "ui", ID: pair.Code, Enabled: thumbs})
	r := httptest.NewRequest("POST", origin+"/command", bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+session)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("pair", w.Code)
	}
	return b
}
func TestReviewTab(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "web.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if s.Invite("admin", new(bytes.Buffer)) != nil || s.EnableX(make([]byte, 32)) != nil {
		t.Fatal("setup")
	}
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("unexpected network"); return 500, "" })
	tx, _ := s.db.Begin()
	if s.x.write(tx, "admin", xRecord{Owner: "11", IDs: map[string][]string{"likes": {"1", "2"}, "bookmarks": {"2"}}}) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	for _, path := range []string{"", "app.css", "app.js"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", origin+"/ui/"+path, nil))
		if path == "" && !bytes.Contains([]byte(w.Header().Get("Content-Security-Policy")), []byte("font-src data:;")) {
			t.Fatal("embedded fonts blocked")
		}
		if path == "app.css" && bytes.Count(w.Body.Bytes(), []byte("data:font/woff2;base64,")) != 2 {
			t.Fatal("expected both local fonts")
		}
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatal(path)
		}
	}
	b := pairTestTab(t, s)
	for _, test := range [][2]string{{"http://other.invalid", origin}, {origin, "http://other.invalid"}} {
		r := httptest.NewRequest("POST", test[0]+"/ui/api", bytes.NewBufferString(`{"Op":"read"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", test[1])
		r.Header.Set("X-Fizz-Tab", b.key)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code < 400 {
			t.Fatal("allowed outside origin")
		}
	}
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	if snap.Thumbnails || len(snap.Queued) != 2 || snap.History.Bookmarks != 1 {
		t.Fatal("snapshot")
	}
	id := snap.History.Rows[0].ID
	b.send(uiRequest{Op: "thumbnail", ID: id}, 403, nil)
	b.send(map[string]any{"Op": "import", "Confirm": true}, 400, nil)
	b.send(uiRequest{Op: "prepare", Action: "schedule"}, 400, nil)
	b.send(uiRequest{Op: "confirm"}, 403, nil)
	req := uiRequest{Op: "prepare", Action: "skip", ID: id}
	b.send(req, 409, nil)
	req.Revision = snap.Revisions[id]
	var approval struct{ Ticket string }
	b.send(req, 200, &approval)
	var row HistoryRow
	b.send(uiRequest{Op: "detail", ID: id}, 200, &row)
	if row.State != "indexed" {
		t.Fatal("premature action")
	}
	confirm := uiRequest{Op: "confirm", Ticket: approval.Ticket}
	b.send(confirm, 200, nil)
	b.send(confirm, 403, nil)
	b.send(uiRequest{Op: "detail", ID: id}, 200, &row)
	if row.State != "skipped" {
		t.Fatal("skip")
	}
	b.send(uiRequest{Op: "prepare", Action: "reopen", ID: id, Revision: req.Revision}, 409, nil)
	if _, err := s.db.Exec("UPDATE users SET session=NULL"); err != nil {
		t.Fatal(err)
	}
	b.send(uiRequest{Op: "read"}, 401, nil)
}
