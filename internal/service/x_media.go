package service

import (
	"crypto/sha1"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

func (s *Server) mediaLookup(u *Account, selected []string, long map[string]bool) (map[string]contracts.XPost, error) {
	return s.lookupWithLimits(u, selected, long, 0, 0, "Media scan")
}
func (s *Server) lookupWithLimits(u *Account, selected []string, long map[string]bool, maxCents, pageLimit int, feature string) (map[string]contracts.XPost, error) {
	x := s.x
	if x == nil || u.User != "admin" || u.Paused {
		return nil, notConnected
	}
	var r xRecord
	var client string
	if x.read(u.tx, u.User, &r) != nil || x.read(u.tx, "client", &client) != nil || r.Token.Access == "" {
		return nil, notConnected
	}
	ids := selected
	if selected == nil {
		seen := map[string]bool{}
		for _, list := range r.IDs {
			for _, id := range list {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	}
	for post := range long {
		if !slices.Contains(ids, post) {
			ids = append(ids, post)
		}
	}
	if len(ids) < 1 || len(ids) > 20 {
		return nil, errors.New("select a window of 1 to 20 unique X posts")
	}
	now := time.Now()
	if maxCents == 0 && pageLimit == 0 {
		maxCents, pageLimit = r.monthly(), r.daily()
	} else if r.Daily != nil {
		maxCents = min(r.monthly(), maxCents)
		pageLimit = min(r.daily(), pageLimit)
	}
	if now.Before(r.RetryAt) {
		return nil, contracts.ErrRate
	}
	r.Budget.rollover(now)
	if day := now.UTC().Format(time.DateOnly); day != r.Day {
		r.Day = day
		r.Pages = 0
	}
	// Reserve standard post and author reads plus an identity refresh.
	cents := 1 + (3*len(ids)+1)/2
	if long != nil {
		cents -= len(ids)
	}
	if r.Pages >= pageLimit {
		return nil, dayFull
	}
	if r.Budget.ReservedCents+cents > maxCents {
		return nil, exhausted
	}
	r.Pages++
	r.Budget.reserve(feature, cents, now)
	api := x.client(u.tx, u.User, client, &r)
	var posts map[string]contracts.XPost
	var err error
	if long == nil {
		posts, err = api.Lookup(ids)
	} else {
		posts, err = api.LookupLong(ids, long, func(n int) bool {
			if r.Pages >= pageLimit || r.Budget.ReservedCents+n+1 > maxCents {
				return false
			}
			r.Pages++
			r.Budget.reserve(feature, n+1, now)
			return true
		})
	}
	r.RetryAt = api.RetryAt
	if errors.Is(err, contracts.ErrAuth) {
		r.Token = contracts.Tokens{}
	}
	if x.write(u.tx, u.User, &r) != nil {
		return nil, internal
	}
	return posts, err
}

func (s *Server) scanX(u *Account, p *contracts.Personal, out *Response) error {
	if s.x == nil {
		return notConnected
	}
	s.x.candidates = map[string]mediaCandidate{}
	posts, err := s.mediaLookup(u, nil, nil)
	if err != nil {
		return err
	}
	if err := s.handles(u, p, out, posts, false); err != nil {
		return err
	}
	var record xRecord
	if s.x.read(u.tx, u.User, &record) != nil {
		return internal
	}
	h, err := s.x.index(u.tx, u.User, &record)
	if err != nil {
		return err
	}
	h.observe(posts)
	return s.x.write(u.tx, historyKey(u.User, record.Owner), h)
}
func (s *Server) handles(u *Account, p *contracts.Personal, out *Response, posts map[string]contracts.XPost, long bool) error {
	var record xRecord
	if s.x.read(u.tx, u.User, &record) != nil {
		return internal
	}
	destination := [3]string{p.Origin, p.Owner, p.Album}
	stats := map[string]int{}
	for _, p := range posts {
		stats[p.State]++
		item := &Item{ID: p.ID, State: State(p.State)}
		for _, f := range p.Files {
			if long && (f.Kind != "video" || f.DurationMS < contracts.LongClipMS) {
				continue
			}
			stats[f.Kind]++
			handle := token()[:20]
			s.x.candidates[handle] = mediaCandidate{post: p, file: f, until: time.Now().Add(10 * time.Minute), owner: record.Owner, destination: destination}
			item.Files = append(item.Files, Attachment{ID: handle, MIME: f.Kind})
		}
		out.Items = append(out.Items, item)
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].ID > out.Items[j].ID })
	out.Message = fmt.Sprintf("Checked %d posts %v", len(posts), stats)
	return nil
}

type mediaCandidate struct {
	digests     map[string]string
	row         *HistoryRow
	assess      bool
	override    Label
	owner       string
	destination [3]string
	post        contracts.XPost
	file        contracts.XAttachment
	until       time.Time
}

// Keep encrypted evidence separate from revocable credentials. Neither X nor
// Immich disconnect should destroy the only map of copies requiring review.
type xCopy struct {
	Direct                                                                   bool
	XOwner, Post, Author, Key, Owner, Origin, Album, Asset, Digest, Checksum string
	Label                                                                    Label
	Model                                                                    string
	Verified                                                                 bool
	Checked, ActionSince                                                     time.Time
	Status                                                                   string
}
type copyLedger map[string]*xCopy

func (x *liveX) ledger(u *Account) (copyLedger, error) {
	ledger := copyLedger{}
	if err := x.read(u.tx, "media:"+u.User, &ledger); err != nil && err != sql.ErrNoRows {
		return nil, internal
	}
	return ledger, nil
}

func (v *xCopy) destination(p *contracts.Personal) *contracts.Personal {
	if v.Direct {
		return p.Library()
	}
	return p
}
func (s *Server) xTransfer(u *Account, c Command, out *Response, r *personalRecord, api *contracts.Client) error {
	if s.x == nil {
		return notConnected
	}
	ledger, e := s.x.ledger(u)
	if e != nil {
		return e
	}
	store := "media:" + u.User
	p := &r.Connection
	for _, v := range ledger {
		if v.Owner != p.Owner || v.Origin != p.Origin || !v.Direct && v.Album != p.Album {
			return errors.New("tracked media belongs to a different destination")
		}
	}
	if c.Value == "x-verify" {
		counts := map[Label]int{}
		for _, v := range ledger {
			ok, err := v.destination(p).VerifyLabel(api, v.Asset, v.Checksum, v.Label)
			if err != nil || !ok {
				return errors.New("could not verify all Immich copies and tags")
			}
			counts[v.Label]++
		}
		out.Message = fmt.Sprintf("Verified %d Immich copies and labels (%d SFW, %d NSFW). No X requests.", len(ledger), counts[Safe], counts[Sensitive])
		return nil
	}
	var record xRecord
	if s.x.read(u.tx, u.User, &record) != nil || record.Token.Access == "" || record.Owner == "" {
		return notConnected
	}
	for _, v := range ledger {
		if v.XOwner != record.Owner {
			return errors.New("reconnect the original X account for tracked media")
		}
	}
	var err error
	if c.Value == "x-reconcile" || c.Value == "x-long" {
		if e := record.requestLimits(&c); e != nil {
			return e
		}
		err = s.reconcileX(u, out, ledger, p, api, c)
	} else {
		candidate, ok := s.x.candidates[c.ID]
		if !ok || time.Now().After(candidate.until) {
			return errors.New("run personal x-scan again")
		}
		if !r.Tagging || s.model.Version() == providers.Version {
			return errors.New("enable tagging and the local classifier first")
		}
		if candidate.owner != record.Owner || candidate.destination != [3]string{p.Origin, p.Owner, p.Album} {
			return errors.New("account or destination changed, rescan")
		}
		found := false
		for _, ids := range record.IDs {
			for _, id := range ids {
				if id == candidate.post.ID {
					found = true
				}
			}
		}
		if !found {
			return errors.New("post no longer in the saved window")
		}
		if _, e := p.Check(api); e != nil {
			return e
		}
		if e := p.Permissions(api, true); e != nil {
			return e
		}
		h, e := s.x.index(u.tx, u.User, &record)
		if e != nil {
			return e
		}
		h.observe(map[string]contracts.XPost{candidate.post.ID: candidate.post})
		row := h.Rows[candidate.post.ID+"/"+candidate.file.Key]
		if row == nil || row.State == "skipped" {
			return errors.New("reopen this entry before importing")
		}
		candidate.row = row
		candidate.digests = h.Digests
		row.Attempts++
		row.Action = "pilot"
		err = s.copyX(u, out, ledger, p, api, candidate)
		if err != nil {
			setState(row, "failed", err.Error())
		}
		h.mergeCopies(ledger, record.Owner)
		if s.x.write(u.tx, historyKey(u.User, record.Owner), h) != nil {
			return internal
		}
	}
	if s.x.write(u.tx, store, ledger) != nil {
		return internal
	}
	return err
}

func (s *Server) copyX(u *Account, out *Response, ledger copyLedger, p *contracts.Personal, api *contracts.Client, a mediaCandidate) error {
	key := a.post.ID + "/" + a.file.Key
	v := ledger[key]
	if v != nil && (sourceState(v, a.post) != "current" || (!v.ActionSince.IsZero() && v.Status != "check-destination")) {
		return errors.New("source needs reconciliation")
	}
	if v != nil && v.Verified {
		ok, e := v.destination(p).VerifyLabel(api, v.Asset, v.Checksum, v.Label)
		if e != nil || !ok {
			return errors.New("existing label or album changed, review manually")
		}
		out.Message = "Existing upload and label verified."
		return nil
	}
	if v != nil && v.Direct != p.IsLibrary() {
		return errors.New("retry at original destination")
	}
	tracked := map[string]bool{a.post.ID: true}
	for _, old := range ledger {
		tracked[old.Post] = true
	}
	if !p.IsLibrary() && len(tracked) > 20 {
		return errors.New("this pilot tracks at most 20 source posts")
	}
	var data []byte
	var e error
	if v != nil {
		data = s.x.reducedPhoto(u.tx, a.owner, a.post.ID, a.file, v.Digest)
	}
	switch {
	case data != nil:
	case a.row != nil:
		data, e = s.x.savedMedia(u.tx, a.owner, a.post.ID, a.file, false)
	default:
		data, e = a.file.Download(s.x.transport)
	}
	if e != nil {
		return e
	}
	sum := providers.Sum(data)
	if v != nil && v.Digest != sum {
		return errors.New("source bytes changed")
	}
	f, sampled, e := providers.InspectTimeline(s.model, data, a.file.DurationMS)
	if e != nil {
		return errors.New("media failed local inspection")
	}
	u.decide(&f)
	if a.row != nil {
		previous := a.digests[a.row.ID]
		if a.digests != nil {
			a.digests[a.row.ID] = sum
		}
		// The full-size version of a photo reviewed at X's reduced size is not
		// a changed attachment.
		if previous != "" && previous != sum && s.x.reducedPhoto(u.tx, a.owner, a.post.ID, a.file, previous) == nil {
			a.row.Override = ""
			setState(a.row, "review", "Attachment changed. Review again.")
			return nil
		}
		a.row.Risk = f.Risk
		a.row.Model = f.Model
		a.row.Label = f.Label
	}
	if a.override.Confirmed() {
		f.Label = a.override
	}

	if !a.override.Confirmed() && f.Label != Sensitive {
		out.Message = "Review required. No score."
		if f.Risk != nil {
			out.Message = fmt.Sprintf("Review required. Risk %.1f%%, sampled=%t, sensitive hint=%t", *f.Risk*100, sampled, a.post.Sensitive)
		}
		if a.row != nil {
			setState(a.row, "review", out.Message)
		}
		return nil
	}
	if a.assess {
		setState(a.row, "ready", "Classified locally. Awaiting import approval.")
		return nil
	}
	if time.Now().After(a.until) {
		return errors.New("source check expired")
	}
	if v == nil {
		for _, old := range ledger {
			if old.Digest == sum {
				out.Message = "Already uploaded from another post, but its tag isn’t finished. Retry that item."
				if old.Verified {
					out.Message = fmt.Sprintf("Already in Immich as %s. Nothing was changed.", old.Label)
				}
				if a.row != nil {
					setState(a.row, "duplicate", out.Message)
				}
				return nil
			}
		}
		digest := sha1.Sum(data)
		v = &xCopy{
			Direct: p.IsLibrary(), XOwner: a.owner, Post: a.post.ID, Key: a.file.Key, Author: a.post.Author,
			Owner: p.Owner, Origin: p.Origin, Album: p.Album,
			Digest: sum, Checksum: base64.StdEncoding.EncodeToString(digest[:]),
			Model: f.Model, Label: f.Label, Checked: time.Now(),
		}
	}
	if v.Label != f.Label {
		return errors.New("classification changed")
	}
	resumed := v.Asset != ""
	created := false
	e = p.SendReviewed(api, data, &v.Asset, &created)
	if created {
		ledger[key] = v
	}
	if e != nil {
		return e
	}
	if !created && !resumed {
		// The owner added this file, or an earlier upload lost its reply. Add
		// only a label the owner chose, and never replace one already there.
		out.Message = "Already in Immich. No new copy or tag was added."
		if a.override.Confirmed() {
			e := p.Tag(api, v.Asset, v.Checksum, v.Label)
			if errors.Is(e, contracts.ErrTagConflict) {
				out.Message = "Already in Immich with a different SFW or NSFW tag. Nothing was changed."
			} else if e != nil {
				return e
			} else {
				out.Message = fmt.Sprintf("Already in Immich. Tagged as %s.", v.Label)
				if a.row != nil {
					a.row.Label = v.Label
				}
			}
		}
		if a.row != nil {
			setState(a.row, "duplicate", out.Message)
		}
		return nil
	}
	if e := p.Tag(api, v.Asset, v.Checksum, v.Label); e != nil {
		return e
	}
	v.Verified = true
	v.ActionSince = time.Time{}
	v.Status = "current"
	out.Message = fmt.Sprintf("Verified private upload and %s tag.", v.Label)
	return nil
}

// X's sensitivity flag is only a hint. It never overrides the owner's label.
func sourceState(v *xCopy, p contracts.XPost) string {
	if p.State != "public" {
		return p.State
	}
	if p.Author != v.Author {
		return "changed"
	}
	for _, f := range p.Files {
		if f.Key == v.Key {
			return "current"
		}
	}
	return "changed"
}

func (s *Server) reconcileX(u *Account, out *Response, ledger copyLedger, p *contracts.Personal, api *contracts.Client, c Command) error {
	long := c.Value == "x-long"
	if len(ledger) == 0 && !long {
		out.Message = "No tracked copies."
		return nil
	}
	var ids []string
	seen := map[string]bool{}
	for _, v := range ledger {
		if !seen[v.Post] {
			ids = append(ids, v.Post)
			seen[v.Post] = true
		}
	}
	remainingPosts := 0
	if !long && len(ids) > 20 {
		oldest := map[string]time.Time{}
		for _, v := range ledger {
			if at, ok := oldest[v.Post]; !ok || v.Checked.Before(at) {
				oldest[v.Post] = v.Checked
			}
		}
		sort.Slice(ids, func(i, j int) bool { return oldest[ids[i]].Before(oldest[ids[j]]) })
		remainingPosts = len(ids) - 20
		ids = ids[:20]
	}
	sort.Strings(ids)
	var filter map[string]bool
	if long {
		filter = seen
		ids = nil
		s.x.candidates = map[string]mediaCandidate{}
	}
	posts, err := s.lookupWithLimits(u, ids, filter, c.BudgetCents, c.DayLimit, lookupFeature(c.Value))
	if err != nil {
		return err
	}
	if long {
		remaining := map[string]contracts.XPost{}
		for id, post := range posts {
			files := []contracts.XAttachment{}
			for _, f := range post.Files {
				if ledger[id+"/"+f.Key] == nil {
					files = append(files, f)
				}
			}
			post.Files = files
			remaining[id] = post
		}
		if e := s.handles(u, p, out, remaining, true); e != nil {
			return e
		}
		out.Message = " " + out.Message
	}
	var record xRecord
	if s.x.read(u.tx, u.User, &record) != nil {
		return internal
	}
	h, e := s.x.index(u.tx, u.User, &record)
	if e != nil {
		return e
	}
	current, alerts := 0, 0
	for key, v := range ledger {
		if _, ok := posts[v.Post]; !ok {
			continue
		}
		v.Checked = time.Now().UTC()
		v.Status = sourceState(v, posts[v.Post])
		if v.Status != "current" {
			for handle, a := range s.x.candidates {
				if a.post.ID == v.Post {
					delete(s.x.candidates, handle)
				}
			}
		}
		if v.Status == "current" {
			ok, e := v.destination(p).VerifyLabel(api, v.Asset, v.Checksum, v.Label)
			if e != nil || !ok {
				v.Status = "check-destination"
			} else {
				v.Verified = true
				setState(h.row(v.Post, v.Key), "imported", "Checksum and label verified")
				v.ActionSince = time.Time{}
				current++
				continue
			}
		}
		if v.destination(p).VerifiedTrashed(api, v.Asset, v.Checksum) {
			setState(h.row(v.Post, v.Key), "removed", "Matching original verified in trash")
			delete(ledger, key)
			for handle, a := range s.x.candidates {
				if a.post.ID == v.Post {
					delete(s.x.candidates, handle)
				}
			}
			continue
		}
		alerts++
		if v.ActionSince.IsZero() {
			v.ActionSince = v.Checked
		}
		out.Message += fmt.Sprintf("\nReview now: asset %s (%s), flagged %s. Review by %s", v.Asset, v.Status, v.ActionSince.Format(time.RFC3339), v.ActionSince.Add(24*time.Hour).Format(time.RFC3339))
	}
	h.mergeCopies(ledger, record.Owner)
	if s.x.write(u.tx, historyKey(u.User, record.Owner), h) != nil {
		return internal
	}
	out.Message = fmt.Sprintf("Verified %d copies, %d need attention. No deletions.", current, alerts) + out.Message
	if remainingPosts > 0 {
		out.Message += fmt.Sprintf("\n%d other posts. Repeat for the least recently checked batch.", remainingPosts)
	}
	return nil
}
