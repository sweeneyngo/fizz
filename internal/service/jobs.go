package service

import (
	"database/sql"
	"errors"
	"fmt"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/localimmich"
	"github.com/sweeneyngo/fizz/internal/providers"
	"maps"
	"time"
)

func (u *Account) destination() providers.Destination {
	if u.remote != nil {
		return u.remote
	}
	return &u.Library
}

type Account struct {
	PersonalSeal []byte `json:",omitempty"`
	tx           *sql.Tx
	active       string
	remote       *localimmich.Destination
	Hashes       map[string]string
	Status
	Feed     providers.Feed
	Library  providers.Library
	Queue    map[string]*Item
	Cache    map[string]Result
	LastSync time.Time
}

func newAccount(name string) *Account {
	return &Account{Status: Status{User: name, Admin: name == "admin", Sources: map[string]bool{}}, Queue: map[string]*Item{}, Cache: map[string]Result{}}
}
func (u *Account) discover(src providers.Source, c providers.Classifier) error {
	if !u.X || u.Paused {
		return errors.New("connect x and resume first")
	}
	for _, source := range []string{"likes", "bookmarks"} {
		if !u.Sources[source] {
			continue
		}
		seen := map[string]bool{}
		cursor := ""
		for page := 1; ; page++ {
			if page > 10 {
				return errors.New("page budget reached")
			}
			posts, next, err := src.Page(source, cursor)
			if err != nil {
				return errors.New("source unavailable")
			}
			for _, p := range posts {
				if p.Restricted {
					continue
				}
				seen[p.ID] = true
				i := u.Queue[p.ID]
				if i == nil {
					i = &Item{ID: p.ID, Owner: u.User, Author: "fixture", URL: "https://example.invalid/posts/" + p.ID, Date: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), State: Pending, Sources: map[string]bool{}}
					for n, name := range p.Media {
						data := providers.Fixture(name)
						hash := providers.Sum(data)
						mime := "image/png"
						if name == "animation" || name == "sunrise" {
							mime = "image/gif"
						}
						i.Files = append(i.Files, Attachment{ID: fmt.Sprint(n + 1), Checksum: hash, MIME: mime})
					}
					u.Queue[p.ID] = i
				}
				if i.State == Pending && len(i.Files) == len(p.Media) {
					for n, name := range p.Media {
						f := &i.Files[n]
						if f.Verified || f.Override.Confirmed() {
							continue
						}
						key := c.Version() + "/" + f.Checksum
						r, ok := u.Cache[key]
						if !ok {
							data := providers.Fixture(name)
							if providers.Sum(data) != f.Checksum {
								return errors.New("source changed")
							}
							r = providers.Classify(c, data)
							if r.Confidence > 0 {
								u.Cache[key] = r
							}
							u.Inferences++
						}
						f.Result = r
					}
				}
				if i.State != Unavailable {
					i.Sources[source] = true
				}
			}
			if next == "" {
				break
			}
			cursor = next
		}
		for _, i := range u.Queue {
			if !seen[i.ID] {
				delete(i.Sources, source)
				delete(i.CleanupSources, source)
			}
		}
	}
	u.LastSync = time.Now()
	return nil
}
func current(src providers.Source, i *Item) bool {
	p, ok := src.Lookup(i.ID)
	if !ok || p.Restricted || len(p.Media) != len(i.Files) {
		return false
	}
	for n, name := range p.Media {
		if providers.Sum(providers.Fixture(name)) != i.Files[n].Checksum {
			return false
		}
	}
	return true
}
func (u *Account) reconcile() {
	for _, i := range u.Queue {
		if i.Import != nil || i.State == Unavailable || current(&u.Feed, i) {
			continue
		}
		i.Move(Unavailable)
		for _, f := range i.Files {
			a, ok := u.Library.Get(f.Asset)
			if !ok || a.Owner != u.User || a.Hash != f.Checksum {
				continue
			}
			referenced := false
			for _, j := range u.Queue {
				if j.State != Unavailable {
					for _, g := range j.Files {
						if g.Asset == a.ID {
							referenced = true
						}
					}
				}
			}
			if !referenced {
				delete(u.Library.Assets, a.ID)
			}
		}
		i.Files = nil
		i.URL = ""
		i.Author = ""
		i.Sources = nil
		i.Error = "source changed"
	}
}
func valid(d providers.Destination, u *Account, f Attachment, placed bool) bool {
	a, ok := d.Get(f.Asset)
	return ok && a.ID == f.Asset && a.Owner == u.User && !a.Trashed && a.Hash == f.Checksum && (!placed || a.Tag == f.Effective() && a.Album == u.Album)
}

var tagConflict = errors.New("duplicate tag conflict, review label or dismiss")

func transferFile(d providers.Destination, u *Account, f *Attachment, data []byte) error {
	f.Verified = false
	if !f.Effective().Confirmed() || len(data) == 0 || providers.Sum(data) != f.Checksum {
		return errors.New("media unavailable")
	}
	if f.Asset == "" {
		id, e := d.Upload(u.User, data)
		if e != nil {
			return errors.New("upload failed")
		}
		f.Asset = id
	}
	if !valid(d, u, *f, false) {
		return errors.New("asset verification failed")
	}
	a, _ := d.Get(f.Asset)
	if a.Tag != f.Effective() {
		if a.Tag != "" {
			return tagConflict
		}
		if d.Tag(a.ID, f.Effective()) != nil {
			return errors.New("tag failed")
		}
	}
	a, _ = d.Get(f.Asset)
	if a.Tag != f.Effective() {
		return errors.New("tag unverified")
	}
	if a.Album != u.Album && d.Place(a.ID, u.Album) != nil {
		return errors.New("album failed")
	}
	// Immich can acknowledge placement before the album query sees it.
	for _, delay := range []time.Duration{0, 50 * time.Millisecond, 150 * time.Millisecond} {
		time.Sleep(delay)
		f.Verified = valid(d, u, *f, true)
		if f.Verified {
			break
		}
	}
	if !f.Verified {
		return errors.New("placement unverified")
	}
	return nil
}
func (u *Account) eligible(i *Item) error {
	if i.Import != nil || u.Paused || !u.X || !u.Immich || u.Album != providers.Album || i.Owner != u.User || len(i.Sources) == 0 || !current(&u.Feed, i) {
		return errors.New("check connections, membership and album consent")
	}
	for s := range i.Sources {
		if !u.Sources[s] {
			return errors.New("source disabled")
		}
	}
	return nil
}
func (u *Account) run(i *Item, d providers.Destination) error {
	if e := u.eligible(i); e != nil {
		return e
	}
	if u.remote != nil && u.remote.Check() != nil {
		return errors.New("Immich account or editor access unavailable")
	}
	if i.State == Pending {
		i.CleanupSources = nil
		if u.Cleanup {
			i.CleanupSources = maps.Clone(i.Sources)
		}
	}
	if i.State != Cleanup && !i.Move(Approved) {
		return errors.New("item needs review or cannot be approved")
	}
	i.Attempts++
	i.Error = ""
	if i.State == Approved {
		p, _ := u.Feed.Lookup(i.ID)
		for n := range i.Files {
			if e := transferFile(d, u, &i.Files[n], providers.Fixture(p.Media[n])); e != nil {
				if errors.Is(e, tagConflict) {
					i.Move(Pending)
					i.CleanupSources = nil
				} else {
					i.Move(Failed)
				}
				i.Error = e.Error()
				return e
			}
		}
		if !i.Move(Verified) {
			return errors.New("verification failed")
		}
		if u.Cleanup && len(i.CleanupSources) > 0 {
			i.Move(Cleanup)
		}
	}
	if i.State == Cleanup && u.Cleanup && len(i.CleanupSources) > 0 {
		for _, f := range i.Files {
			if !valid(d, u, f, true) {
				i.Error = "asset changed"
				return errors.New(i.Error)
			}
		}
		for _, s := range []string{"likes", "bookmarks"} {
			if !i.Sources[s] || !i.CleanupSources[s] {
				continue
			}
			if u.Feed.Remove(s, i.ID) != nil {
				i.Error = "cleanup failed"
				return errors.New(i.Error)
			}
			delete(i.Sources, s)
			delete(i.CleanupSources, s)
			u.Removals++
		}
	}
	i.Move(Complete)
	return nil
}
