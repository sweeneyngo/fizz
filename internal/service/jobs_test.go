package service

import (
	"encoding/json"
	"errors"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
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
