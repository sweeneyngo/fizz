package service

import (
	"encoding/json"
	"errors"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
	"image"
	"path/filepath"
	"testing"
	"time"
)

type interrupted struct{ providers.Feed }

func (f interrupted) Page(source, cursor string) ([]providers.Post, string, error) {
	if cursor != "" {
		return nil, "", errors.New("interrupted")
	}
	return f.Feed.Page(source, cursor)
}
func account(t *testing.T) *Account {
	t.Helper()
	u := newAccount("admin")
	u.X = true
	u.Immich = true
	u.Cleanup = true
	u.Album = providers.Album
	u.Sources["likes"] = true
	if e := u.discover(&u.Feed, providers.Mock{}); e != nil {
		t.Fatal(e)
	}
	return u
}
func TestIncompleteScan(t *testing.T) {
	u := account(t)
	if u.discover(&interrupted{}, providers.Mock{}) == nil || !u.Queue["104"].Sources["likes"] {
		t.Fatal("incomplete scan lost membership")
	}
}
func TestVerifyBeforeRemoval(t *testing.T) {
	for _, mode := range []string{"wrong-owner", "trashed", "wrong-tag", "wrong-album", "revoked", "disabled", "changed"} {
		t.Run(mode, func(t *testing.T) {
			u := account(t)
			i := u.Queue["101"]
			u.Feed.FailCleanup = true
			if u.run(i, &u.Library) == nil || i.State != Cleanup {
				t.Fatal("expected cleanup failure")
			}
			a, _ := u.Library.Get(i.Files[0].Asset)
			switch mode {
			case "wrong-owner":
				a.Owner = "member"
			case "trashed":
				a.Trashed = true
			case "wrong-tag":
				a.Tag = Sensitive
			case "wrong-album":
				a.Album = "different"
			case "revoked":
				u.X = false
			case "disabled":
				u.Sources["likes"] = false
			case "changed":
				u.Feed.Changes = map[string]string{"101": "private"}
			}
			u.Library.Assets[a.ID] = a
			if u.run(i, &u.Library) == nil || u.Removals != 0 || u.Library.Uploads != 1 {
				t.Fatal("unsafe retry")
			}
		})
	}
}
func TestPoll(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "test.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	u := account(t)
	u.Queue = map[string]*Item{}
	for _, mode := range []string{"off", "paused", "disconnected", "enabled"} {
		u.Poll = mode != "off"
		u.Paused = mode == "paused"
		u.X = mode != "disconnected"
		b, _ := json.Marshal(u)
		if _, e = s.db.Exec("INSERT OR REPLACE INTO users(name,data) VALUES('admin',?)", b); e != nil {
			t.Fatal(e)
		}
		if e = s.Tick(time.Now().Add(2 * time.Hour)); e != nil {
			t.Fatal(e)
		}
		if e = s.db.QueryRow("SELECT data FROM users").Scan(&b); e != nil {
			t.Fatal(e)
		}
		var result Account
		if json.Unmarshal(b, &result) != nil || (len(result.Queue) > 0) != (mode == "enabled") {
			t.Fatal(mode)
		}
	}
}
func TestNoRetroactiveCleanup(t *testing.T) {
	u := account(t)
	u.Cleanup = false
	i := u.Queue["101"]
	u.Library.FailTag = true
	if u.run(i, &u.Library) == nil {
		t.Fatal("expected failure")
	}
	u.Cleanup = true
	if e := u.run(i, &u.Library); e != nil || u.Removals != 0 {
		t.Fatal("later consent applied to old approval")
	}
}

func TestConflictingDuplicate(t *testing.T) {
	u := account(t)
	if e := u.run(u.Queue["101"], &u.Library); e != nil {
		t.Fatal(e)
	}
	i := u.Queue["102"]
	i.Files[0].Override = Sensitive
	if u.run(i, &u.Library) == nil || i.State != Pending || u.Removals != 1 {
		t.Fatal("conflict did not return to review")
	}
	a, _ := u.Library.Get(i.Files[0].Asset)
	if a.Tag != Safe {
		t.Fatal("original changed")
	}
	i.Files[0].Override = Safe
	if e := u.run(i, &u.Library); e != nil || u.Library.Uploads != 2 {
		t.Fatal("cannot resolve duplicate")
	}
}
func TestLaterMembership(t *testing.T) {
	for _, fail := range []bool{false, true} {
		u := account(t)
		u.Feed.FailCleanup = fail
		i := u.Queue["101"]
		if (u.run(i, &u.Library) != nil) != fail {
			t.Fatal("unexpected cleanup result")
		}
		u.Sources["bookmarks"] = true
		if e := u.discover(&u.Feed, providers.Mock{}); e != nil {
			t.Fatal(e)
		}
		if fail {
			if e := u.run(i, &u.Library); e != nil {
				t.Fatal(e)
			}
		}
		if !i.Sources["bookmarks"] || u.Removals != 1 {
			t.Fatal("lost later bookmark")
		}
	}
}
func TestBulkEligibility(t *testing.T) {
	u := account(t)
	u.Sources["bookmarks"] = true
	if e := u.discover(&u.Feed, providers.Mock{}); e != nil {
		t.Fatal(e)
	}
	u.Sources["likes"] = false
	for _, dry := range []bool{true, false} {
		var out Response
		e := selected(u, Command{Op: "approve", Source: "bookmarks", All: true, Confirm: true, DryRun: dry, Album: providers.Album}, &out, "admin")
		if e != nil || len(out.Items) != 1 || out.Items[0].ID != "103" {
			t.Fatalf("dry=%v got %d %v", dry, len(out.Items), e)
		}
	}
}

type delayedAlbum struct {
	providers.Library
	reads int
}

func (d *delayedAlbum) Get(id string) (providers.Asset, bool) {
	a, ok := d.Library.Get(id)
	if a.Album != "" && d.reads == 0 {
		d.reads++
		a.Album = ""
	}
	return a, ok
}
func TestDelayedAlbumReadback(t *testing.T) {
	u := account(t)
	d := &delayedAlbum{}
	if e := u.run(u.Queue["101"], d); e != nil || d.Uploads != 1 || u.Removals != 1 {
		t.Fatal("confirmation should retry only the read", e)
	}
}

type changingModel struct {
	version string
	calls   int
	fail    bool
}

func (m *changingModel) Version() string { return m.version }
func (m *changingModel) Predict(_ image.Image) (Result, error) {
	m.calls++
	if m.fail {
		return Result{}, errors.New("unavailable")
	}
	return Result{Label: Safe, Model: m.version, Confidence: .99}, nil
}
func TestUpgradeAndFailure(t *testing.T) {
	u := account(t)
	if e := u.run(u.Queue["101"], &u.Library); e != nil {
		t.Fatal(e)
	}
	u.Queue["104"].Files[0].Override = Sensitive
	m := &changingModel{version: "test-v2", fail: true}
	s := Server{model: m}
	s.prepare(u)
	if u.Queue["102"].Ready() {
		t.Fatal("old fixture label still active")
	}
	syncFeed := func() {
		t.Helper()
		if e := u.discover(&u.Feed, m); e != nil {
			t.Fatal(e)
		}
	}
	syncFeed()
	if u.Queue["102"].Ready() || m.calls != 1 {
		t.Fatal("failed prediction accepted")
	}
	m.fail = false
	syncFeed()
	syncFeed()
	if m.calls != 2 || !u.Queue["102"].Ready() {
		t.Fatal("cache or retry")
	}
	if u.Queue["101"].Files[0].Model != providers.Version || u.Queue["104"].Files[0].Effective() != Sensitive {
		t.Fatal("rewrote verified or manual decision")
	}
	m.version = "test-v3"
	syncFeed()
	if m.calls != 3 || u.Queue["102"].Files[0].Model != m.version {
		t.Fatal("old version reused")
	}
}

func TestIncompleteTransferCannotReuseFixtureDecision(t *testing.T) {
	u := account(t)
	i := u.Queue["101"]
	u.Library.FailTag = true
	if e := u.run(i, &u.Library); e == nil {
		t.Fatal("expected failure")
	}
	s := Server{model: &changingModel{version: "real-v1"}}
	s.prepare(u)
	if i.State != Pending || i.Ready() || i.CleanupSources != nil || i.Files[0].Asset == "" {
		t.Fatal("stale approval survived upgrade")
	}
}
