package service

import (
	"errors"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
	"sort"
	"time"
)

func (u *Account) setCleanup(on bool) {
	u.Cleanup = on
	if !on {
		for _, i := range u.Queue {
			i.CleanupSources = nil
			if i.State == Cleanup {
				i.Move(Complete)
				i.Error = ""
			}
		}
	}
}
func setting(u *Account, c Command) error {
	if c.Enabled == c.Disabled {
		return errors.New("choose --enabled or --disabled")
	}
	switch c.Value {
	case "sync":
		if c.Source != "likes" && c.Source != "bookmarks" {
			return errors.New("choose likes or bookmarks")
		}
		u.Sources[c.Source] = c.Enabled
	case "poll":
		u.Poll = c.Enabled
	case "refresh":
		u.Refresh = c.Enabled
	case "delegate":
		u.Delegate = c.Enabled
	case "cleanup":
		if c.Enabled && !c.Confirm {
			return errors.New("confirm cleanup with --confirm")
		}
		u.setCleanup(c.Enabled)
	case "album":
		if c.Enabled && (c.Album != providers.Album || !c.Confirm) {
			return errors.New("confirm --album Artwork --confirm")
		}
		if c.Enabled {
			u.Album = c.Album
		} else {
			u.Album = ""
			u.cancelJobs()
		}
	default:
		return errors.New("unknown setting")
	}
	return nil
}
func (s *Server) command(u *Account, actor string, c Command, out *Response) error {
	owner := actor == u.User
	if !owner {
		switch c.Op {
		case "list", "show", "sync", "status", "approve", "dismiss", "retry", "label":
		default:
			return errors.New("owner only")
		}
	}
	if c.All && c.Op != "approve" && c.Op != "sync" {
		return errors.New("invalid bulk command")
	}
	if c.DryRun && c.Op != "approve" {
		return errors.New("dry run requires approve")
	}
	if !(c.Op == "x" && c.Value == "backfill" && c.Source == "folders") && c.Op != "personal" && c.Source != "" && c.Source != "likes" && c.Source != "bookmarks" && !(c.Op == "list" && c.Source == "manual") {
		return errors.New("unknown source")
	}
	if c.Op == "x" {
		return s.historyCommand(u, c, out)
	}
	if c.Op == "personal" {
		return s.personalCommand(u, c, out)
	}
	i := u.Queue[c.ID]
	if i != nil && i.Import != nil && !owner {
		i = nil
	}
	if i != nil && i.Import != nil {
		if c.All {
			return errors.New("owner only, select one import")
		}
		return s.manual(u, i, c, out)
	}
	switch c.Op {
	case "import":
		return s.stage(u, c, out)
	case "jobs":
		jobs(u, out)
	case "thresholds":
		if e := u.limits(c); e != nil {
			return e
		}
		out.Status = append(out.Status, u.Status)
	case "immich-check":
		if u.remote == nil || u.remote.Check() != nil {
			return errors.New("local Immich identity or album check failed")
		}
		out.Message = "Local Immich identity and shared Artwork access verified"
	case "connect", "disconnect":
		on := c.Op == "connect"
		switch c.Value {
		case "x":
			u.X = on
			if !on {
				u.setCleanup(false)
				u.Sources = map[string]bool{}
				u.Refresh = false
				u.Poll = false
			}
		case "immich":
			if on && u.remote != nil && u.remote.Check() != nil {
				return errors.New("check local Immich identity and album access")
			}
			u.Immich = on
			if !on {
				u.Album = ""
				u.cancelJobs()
			}
		default:
			return errors.New("choose x or immich")
		}
	case "pause", "resume":
		u.Paused = c.Op == "pause"
	case "config":
		return setting(u, c)
	case "status":
		u.Classifier = u.active
		u.Destination = "fixture"
		if u.remote == nil {
			u.Assets = len(u.Library.Assets)
			u.Uploads = u.Library.Uploads
		} else {
			u.Destination = "local-immich"
			ids := map[string]bool{}
			for _, i := range u.Queue {
				for _, f := range i.Files {
					if f.Verified {
						ids[f.Asset] = true
					}
				}
			}
			u.Assets = len(ids)
		}
		out.Status = append(out.Status, u.Status)
	case "sync", "reconcile", "list":
		if c.Op != "list" || u.Refresh && u.X && !u.Paused && !c.DryRun && time.Since(u.LastSync) > 15*time.Minute {
			if !u.X || u.Paused {
				return errors.New("source unavailable")
			}
			u.reconcile()
			if c.Op != "reconcile" {
				if e := u.discover(&u.Feed, s.model); e != nil {
					return e
				}
			}
		}
		return selected(u, c, out, actor)
	case "approve":
		if c.All {
			return selected(u, c, out, actor)
		}
		if c.ID == "" || i == nil || i.State != Pending {
			return errors.New("select a pending item")
		}
		if c.Album != "" && c.Album != u.Album {
			return errors.New("album not authorized")
		}
		if err := u.eligible(i); err != nil {
			return err
		}
		if !i.Ready() {
			return errors.New("review labels or retain as link")
		}
		if c.DryRun {
			out.Items = append(out.Items, i)
			return nil
		}
		i.Actor = actor
		if e := u.run(i, u.destination()); e != nil {
			return e
		}
		out.Items = append(out.Items, i)
	case "show", "retry", "dismiss", "label":
		if i == nil {
			return errors.New("unknown item")
		}
		switch c.Op {
		case "dismiss":
			if !i.Move(Dismissed) {
				return errors.New("cannot dismiss")
			}
			i.Actor = actor
		case "label":
			if i.State != Pending || !Label(c.Value).Confirmed() {
				return errors.New("choose SFW or NSFW on pending item")
			}
			found := false
			for n, f := range i.Files {
				if f.ID == c.File {
					i.Files[n].Override = Label(c.Value)
					found = true
				}
			}
			if !found {
				return errors.New("select attachment with --file")
			}
		case "retry":
			if i.State != Failed && i.State != Cleanup {
				return errors.New("nothing to retry")
			}
			if e := u.run(i, u.destination()); e != nil {
				return e
			}
		}
		out.Items = append(out.Items, i)
	case "simulate":
		if !s.faults {
			return errors.New("simulation disabled")
		}
		switch c.Value {
		case "tag":
			u.Library.FailTag = true
		case "album":
			u.Library.FailAlbum = true
		case "cleanup":
			u.Feed.FailCleanup = true
		case "deleted", "private", "edited":
			if i == nil {
				return errors.New("unknown item")
			}
			if u.Feed.Changes == nil {
				u.Feed.Changes = map[string]string{}
			}
			u.Feed.Changes[c.ID] = c.Value
			u.reconcile()
		default:
			return errors.New("unknown fault")
		}
	default:
		return errors.New("unknown command")
	}
	return nil
}
func selected(u *Account, c Command, out *Response, actor string) error {
	bulk := c.Op == "approve"
	if bulk && (c.ID != "" || !c.DryRun && (!c.Confirm || c.Album != providers.Album || u.Album != c.Album)) {
		return errors.New("bulk needs --album Artwork --confirm or --dry-run")
	}
	var since time.Time
	if c.Since != "" {
		var e error
		since, e = time.Parse("2006-01-02", c.Since)
		if e != nil {
			return errors.New("use YYYY-MM-DD")
		}
	}
	ids := make([]string, 0, len(u.Queue))
	for id := range u.Queue {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		i := u.Queue[id]
		if i.Import != nil && (bulk || actor != u.User) {
			continue
		}
		if c.Source != "" && !i.Sources[c.Source] || c.Status != "" && string(i.State) != c.Status || i.Date.Before(since) {
			continue
		}
		if bulk {
			if i.State != Pending || !i.Ready() || u.eligible(i) != nil {
				continue
			}
			if !c.DryRun {
				i.Actor = actor
				if e := u.run(i, u.destination()); e != nil {
					return e
				}
			}
		}
		out.Items = append(out.Items, i)
	}
	return nil
}
