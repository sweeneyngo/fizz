package service

import (
	"errors"
	"sort"
	"strconv"
	"time"

	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

func (u *Account) thresholds() {
	if u.SensitiveMin == 0 {
		u.SafeMax = 5
		u.SensitiveMin = 90
	}
}
func (u *Account) decide(f *Attachment) {
	u.thresholds()
	f.Label = Review
	if f.Risk == nil {
		return
	}
	switch {
	case *f.Risk <= float64(u.SafeMax)/100:
		f.Label = Safe
	case *f.Risk >= float64(u.SensitiveMin)/100:
		f.Label = Sensitive
	}
}
func (u *Account) limits(c Command) error {
	a, e := strconv.Atoi(c.ID)
	b, err := strconv.Atoi(c.Value)
	if e != nil || err != nil || a < 0 || a >= 50 || b <= 50 || b > 100 {
		return errors.New("use thresholds SAFE_MAX (0-49) NSFW_MIN (51-100)")
	}
	u.SafeMax = a
	u.SensitiveMin = b
	for _, i := range u.Queue {
		if i.Import != nil && i.State == Pending && !i.Import.Queued {
			u.decide(&i.Files[0])
		}
	}
	return nil
}
func (s *Server) stage(u *Account, c Command, out *Response) error {
	if u.Paused || len(c.Media) == 0 || len(c.Media) > MaxImport {
		return errors.New("resume and provide a file up to 128 MiB")
	}
	sum := providers.Sum(c.Media)
	id := "m" + sum[:16]
	if i := u.Queue[id]; i != nil {
		if i.Import == nil || i.Files[0].Checksum != sum {
			return errors.New("identifier collision")
		}
		if i.State != Dismissed {
			out.Items = []*Item{i}
			out.Message = "Exact duplicate, kept " + id
			return nil
		}
	}
	var total int64
	if u.tx.QueryRow("SELECT coalesce(sum(length(body)),0) FROM staged WHERE owner=?", u.User).Scan(&total) != nil {
		return internal
	}
	if total+int64(len(c.Media)) > 512<<20 {
		return errors.New("staging full, dismiss or finish pending imports")
	}
	f, v, e := providers.Inspect(s.model, c.Media)
	if e != nil {
		return e
	}
	f.Checksum = sum
	u.decide(&f)
	nearest := 7
	for _, old := range u.Queue {
		if old.Import == nil || old.State == Dismissed {
			continue
		}
		if d := providers.Similarity(v, old.Import); d < nearest || d == nearest && old.ID < v.Similar {
			nearest = d
			v.Similar = old.ID
		}
	}
	if _, e = u.tx.Exec("INSERT INTO staged(owner,id,body) VALUES(?,?,?)", u.User, id, c.Media); e != nil {
		return internal
	}
	i := &Item{Owner: u.User, ID: id, Date: time.Now().UTC(), Sources: map[string]bool{"manual": true}, State: Pending, Import: v, Files: []Attachment{f}}
	u.Queue[id] = i
	out.Items = []*Item{i}
	if f.Risk != nil {
		u.Inferences++
	}
	return nil
}
func (u *Account) drop(i *Item) error {
	if _, e := u.tx.Exec("DELETE FROM staged WHERE owner=? AND id=?", u.User, i.ID); e != nil {
		return internal
	}
	return nil
}
func (u *Account) transfer(i *Item) error {
	if u.Paused || !u.Immich || u.Album != providers.Album || i.Owner != u.User || !i.Ready() || !i.Move(Approved) {
		return errors.New("resume, review the label and confirm Artwork first")
	}
	i.Actor = u.User
	i.Attempts++
	i.Error = ""
	var data []byte
	if u.tx.QueryRow("SELECT body FROM staged WHERE owner=? AND id=?", u.User, i.ID).Scan(&data) != nil {
		return internal
	}
	if e := transferFile(u.destination(), u, &i.Files[0], data); e != nil {
		i.Error = e.Error()
		if errors.Is(e, tagConflict) {
			i.Move(Pending)
			i.Import.Queued = false
		} else {
			i.Move(Failed)
		}
		return e
	}
	if !i.Move(Verified) || !i.Move(Complete) {
		return internal
	}
	i.Import.Queued = false
	return u.drop(i)
}
func (s *Server) manual(u *Account, i *Item, c Command, out *Response) error {
	v := i.Import
	switch c.Op {
	case "show":
	case "cancel":
		if !v.Queued {
			return errors.New("not queued")
		}
		v.Queued = false
		if i.State == Pending {
			u.decide(&i.Files[0])
		}
	case "dismiss":
		if v.Queued || i.State != Pending && i.State != Failed {
			return errors.New("cancel queued work first or choose an unfinished import")
		}
		if i.State == Failed {
			i.Move(Pending)
		}
		i.Move(Dismissed)
		i.Error = ""
		if e := u.drop(i); e != nil {
			return e
		}
	case "label", "rescore":
		if i.State != Pending || v.Queued {
			return errors.New("choose a pending, unqueued import")
		}
		f := &i.Files[0]
		if c.Op == "label" {
			if c.File != "" && c.File != "1" || !Label(c.Value).Confirmed() && c.Value != "reset" {
				return errors.New("choose SFW, NSFW or reset")
			}
			f.Override = Label(c.Value)
			if c.Value == "reset" {
				f.Override = ""
				if f.Model != u.active {
					f.Result = Result{Label: Review, Model: u.active}
				}
			}
		} else {
			var data []byte
			if u.tx.QueryRow("SELECT body FROM staged WHERE owner=? AND id=?", u.User, i.ID).Scan(&data) != nil || providers.Sum(data) != f.Checksum {
				return internal
			}
			a, _, e := providers.Inspect(s.model, data)
			if e != nil {
				return e
			}
			i.Error = ""
			f.Result = a.Result
			u.decide(f)
			if f.Risk != nil {
				u.Inferences++
			}
		}
	case "queue", "approve", "retry":
		if u.remote == nil && !s.faults {
			return errors.New("review only, no real Immich destination configured")
		}
		if v.Queued || u.Paused || !u.Immich || u.Album != providers.Album || !i.Ready() || i.State != Pending && i.State != Failed {
			return errors.New("check queue, label, connection and album consent")
		}
		if c.DryRun {
			break
		}
		if !c.Confirm || c.Album != providers.Album {
			return errors.New("sharing the original requires --album Artwork --confirm")
		}
		if c.Op == "queue" {
			v.Queued = true
			v.Next = time.Now().UTC()
			v.Retries = 0
		} else if e := u.transfer(i); e != nil {
			return e
		}
	default:
		return errors.New("invalid manual operation")
	}
	out.Items = append(out.Items, i)
	return nil
}

// One due item per owner per tick. Persist retry deadlines with the job.
func (u *Account) work(now time.Time) error {
	if u.Paused || !u.Immich || u.Album != providers.Album {
		return nil
	}
	var next *Item
	for _, i := range u.Queue {
		if v := i.Import; v != nil && v.Queued && !now.Before(v.Next) && (next == nil || v.Next.Before(next.Import.Next)) {
			next = i
		}
	}
	if next == nil {
		return nil
	}
	v := next.Import
	if e := u.transfer(next); e != nil {
		if errors.Is(e, internal) {
			return e
		}
		if next.State != Failed || v.Retries >= 3 {
			v.Queued = false
		} else {
			v.Next = now.Add(time.Minute << v.Retries)
			v.Retries++
		}
	}
	return nil
}
func jobs(u *Account, out *Response) {
	for _, i := range u.Queue {
		if i.Import != nil {
			out.Items = append(out.Items, i)
		}
	}
	sort.Slice(out.Items, func(a, b int) bool { return out.Items[a].Date.Before(out.Items[b].Date) })
}
func (u *Account) cancelJobs() {
	for _, i := range u.Queue {
		if i.Import != nil {
			i.Import.Queued = false
		}
	}
}
