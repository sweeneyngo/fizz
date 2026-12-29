package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

func (s *Server) historyCommand(u *Account, c Command, out *Response) error {
	if s.x == nil || u.User != "admin" || !u.Admin {
		return errors.New("requires Mac admin")
	}
	var r xRecord
	if s.x.read(u.tx, u.User, &r) != nil || r.Owner == "" {
		return notConnected
	}
	h, e := s.x.index(u.tx, u.User, &r)
	if e != nil {
		return e
	}
	ledger, e := s.x.ledger(u)
	if e != nil {
		return e
	}
	h.mergeCopies(ledger, r.Owner)
	err := s.historyAction(u, c, out, &r, h, ledger)
	if s.x.write(u.tx, historyKey(u.User, r.Owner), h) != nil {
		return internal
	}
	return err
}
func (s *Server) historyAction(u *Account, c Command, out *Response, r *xRecord, h *historyIndex, ledger copyLedger) error {
	switch c.Value {
	case "current", "inbox", "history", "detail", "review", "queue":
		return h.report(c, out)
	}
	if !c.Confirm {
		return errors.New("use --confirm for this action")
	}
	if e := r.requestLimits(&c); e != nil {
		return e
	}
	row := h.find(c.ID)
	if row != nil && h.inactive(row) {
		return errors.New("inactive link")
	}
	if c.Value == "skip" || c.Value == "reopen" {
		if row == nil || row.Destination != "" || ledger[row.Post+"/"+row.Key] != nil {
			return errors.New("choose an unimported entry")
		}
		if c.Value == "skip" {
			if !slices.Contains([]string{"indexed", "pending", "ready", "review", "failed"}, row.State) {
				return errors.New("not skippable")
			}
			setState(row, "skipped", "Skipped by owner")
		} else {
			if row.State != "skipped" {
				return errors.New("choose a skipped entry")
			}
			state := "pending"
			if row.Key == "" {
				state = "indexed"
			}
			setState(row, state, "Reopened by owner")
		}
		out.Message = row.State
		return nil
	}
	if u.Paused || r.Token.Access == "" {
		return notConnected
	}
	if c.Value == "refresh" || c.Value == "recent" {
		return s.x.refresh(u, c, r, h, out)
	}
	if c.Value == "backfill" {
		return s.x.backfill(u, c, r, h, out)
	}
	if c.Value == "inspect" || c.Value == "retry" && row != nil && row.Key == "" && row.State == "failed" {
		var ids []string
		if c.ID != "" {
			if row == nil || row.State == "skipped" {
				return errors.New("choose an active entry")
			}
			ids = []string{row.Post}
		}
		posts, e := s.lookupWithLimits(u, ids, nil, c.BudgetCents, c.DayLimit, lookupFeature(c.Value))
		if e != nil {
			if row != nil && row.Key == "" && row.State != "expanded" {
				setState(row, "failed", e.Error())
			}
			return e
		}
		h.observe(posts)
		h.mergeCopies(ledger, r.Owner)
		out.Message = fmt.Sprintf("Checked %d posts. No downloads.", len(posts))
		return nil
	}
	if row == nil || row.Key == "" {
		return errors.New("inspect a post first and select an attachment ID")
	}
	switch c.Value {
	case "assess", "import":
		if row.State != "pending" && row.State != "ready" {
			return errors.New("choose a pending or ready entry")
		}
	case "retry":
		v := ledger[row.Post+"/"+row.Key]
		retryTag := row.State == "attention" && v != nil && !v.Verified && v.Status == "check-destination"
		if row.State != "failed" && !retryTag {
			return errors.New("choose a failed entry")
		}
	case "resolve":
		if !canLabel(row) || !c.Label.Confirmed() {
			return errors.New("choose a review entry and SFW or NSFW")
		}
	default:
		return errors.New("unknown action")
	}
	if s.model.Version() == providers.Version {
		return errors.New("local classifier required")
	}
	if c.Value == "retry" && row.Action == "" && ledger[row.Post+"/"+row.Key] == nil {
		return errors.New("no prior attachment action")
	}
	if c.Value != "retry" {
		row.Action = c.Value
		row.Override = c.Label
	}
	if row.Action != "resolve" {
		row.Override = ""
	}
	for _, v := range ledger {
		if v.XOwner != r.Owner {
			return errors.New("reconnect original X owner")
		}
	}
	var dest personalRecord
	if s.personalVault == nil || s.personalVault.Decode(u.User, personalPurpose, u.PersonalSeal, &dest) != nil {
		return errors.New("connect Immich first")
	}
	p := dest.Connection.Library()
	for _, v := range ledger {
		if p.Owner != v.Owner || p.Origin != v.Origin {
			return errors.New("destination changed")
		}
	}
	if v := ledger[row.Post+"/"+row.Key]; !dest.LibraryOnly && (v != nil && !v.Direct || row.Action == "pilot") {
		p = &dest.Connection
	}
	assess := row.Action == "assess"
	api := &contracts.Client{Transport: s.personalTransport}
	if !assess {
		if !dest.Tagging {
			return errors.New("enable tagging first")
		}
		if _, e := p.Check(api); e != nil {
			return e
		}
		if e := p.Permissions(api, true); e != nil {
			return e
		}
	}
	posts, e := s.lookupWithLimits(u, []string{row.Post}, nil, c.BudgetCents, c.DayLimit, lookupFeature(c.Value))
	if e != nil {
		setState(row, "failed", e.Error())
		return e
	}
	h.observe(posts)
	post := posts[row.Post]
	if post.State != "public" {
		return errors.New("source cannot be verified, no download")
	}
	for _, f := range post.Files {
		if f.Key != row.Key {
			continue
		}
		row.Attempts++
		setState(row, "attempt", row.Action)
		a := mediaCandidate{digests: h.Digests, row: row, owner: r.Owner, post: post, file: f, until: time.Now().Add(10 * time.Minute), assess: assess, override: row.Override}
		e = s.copyX(u, out, ledger, p, api, a)
		if s.x.write(u.tx, "media:"+u.User, ledger) != nil {
			return internal
		}
		if e != nil {
			setState(row, "failed", e.Error())
			return e
		}
		h.mergeCopies(ledger, r.Owner)
		switch row.State {
		case "imported":
			out.Message = "Saved to Immich as " + string(row.Label) + "."
		case "duplicate":
			out.Message = "Already in Immich. No new copy was added."
		case "review":
			out.Message = "Check the attachment and choose a label to save it."
		case "ready":
			out.Message = "Classification complete. Choose a label to save it."
		default:
			out.Message = "Check the item’s history before trying again."
		}
		return nil
	}
	return errors.New("attachment no longer present")
}

// Each call commits one page. Network failures preserve both cursors, while
// charging the reservation and preserving any rotated OAuth grant.
func (x *liveX) backfill(u *Account, c Command, r *xRecord, h *historyIndex, out *Response) error {
	source := c.Source
	if source != "likes" && source != "bookmarks" && source != "folders" {
		return errors.New("choose --source likes or bookmarks")
	}
	if source == "folders" && !c.Restart && len(h.Folders) > 0 {
		source = "folder/" + h.Folders[0]
	}
	cursor, ok := h.Next[source]
	if c.Restart {
		cursor = ""
	} else if ok && cursor == "" {
		out.Message = source + " complete"
		return nil
	}
	now := time.Now()
	if now.Before(r.RetryAt) {
		return contracts.ErrRate
	}
	r.Budget.rollover(now)
	if today := now.UTC().Format(time.DateOnly); r.Day != today {
		r.Day = today
		r.Pages = 0
	}
	if r.Pages >= c.DayLimit {
		return errors.New("daily X page limit reached")
	}
	if c.PageSize == 0 {
		c.PageSize = 100
	}
	if c.PageSize < 5 || c.PageSize > 100 {
		return errors.New("choose 5 to 100 links per page")
	}
	if c.Source == "folders" {
		c.PageSize = 20
	}
	size := min(c.PageSize, 2*(c.BudgetCents-r.Budget.ReservedCents-1))
	if size < 5 {
		return exhausted
	}
	var client string
	if x.read(u.tx, "client", &client) != nil {
		return internal
	}
	r.Pages++
	r.Budget.reserve("Backfill · "+c.Source, 1+(size+1)/2, now)
	api := x.client(u.tx, u.User, client, r)
	ids, next, e := api.Page(source, cursor, size)
	r.RetryAt = api.RetryAt
	if errors.Is(e, contracts.ErrAuth) {
		r.Token = contracts.Tokens{}
	}
	if x.write(u.tx, u.User, r) != nil {
		return internal
	}
	if e != nil {
		h.LastError[source] = e.Error()
		return e
	}
	marker := func(v string) string { return source + ":" + providers.Sum([]byte(v)) }
	if c.Restart {
		for k := range h.Seen {
			if strings.HasPrefix(k, source+":") || source == "folders" && strings.HasPrefix(k, "folder/") {
				delete(h.Seen, k)
			}
		}
	}
	if next != "" && (cursor == next || h.Seen[marker(next)]) {
		h.LastError[source] = "Repeated pagination token"
		return errors.New("pagination stalled, checkpoint preserved")
	}
	switch {
	case source == "folders":
		if c.Restart {
			h.Folders = nil
			for k := range h.Next {
				if strings.HasPrefix(k, "folder/") {
					delete(h.Next, k)
				}
			}
		}
		for _, id := range ids {
			if _, done := h.Next["folder/"+id]; !done && !slices.Contains(h.Folders, id) {
				h.Folders = append(h.Folders, id)
			}
		}
	case strings.HasPrefix(source, "folder/"):
		h.discover("bookmarks", ids)
		if next == "" {
			h.Folders = h.Folders[1:]
		}
	default:
		h.discover(source, ids)
	}
	h.Seen[marker(cursor)] = true
	h.Next[source] = next
	delete(h.LastError, source)
	if c.Restart && len(ids) == 0 && next == "" && source != "folders" {
		for _, r := range h.Rows {
			if strings.Contains(r.Sources, source) {
				h.LastError[source] = "Empty refresh. Earlier links retained, coverage uncertain."
				break
			}
		}
	}
	out.Message = fmt.Sprintf("%s  received=%d more=%t requests=%d reserved-cents=%d", c.Source, len(ids), next != "" || c.Source == "folders" && (len(h.Folders) > 0 || h.Next["folders"] != ""), r.Pages, r.Budget.ReservedCents)
	return nil
}

func (r *xRecord) requestLimits(c *Command) error {
	if r.Daily != nil && (c.BudgetCents > r.monthly() || c.DayLimit > r.daily()) {
		return errors.New("exceeds configured limits")
	}
	if c.BudgetCents == 0 {
		c.BudgetCents = r.monthly()
	}
	if c.DayLimit == 0 {
		c.DayLimit = r.daily()
	}
	if c.BudgetCents < 1 || c.BudgetCents > 1000 || c.DayLimit < 1 || c.DayLimit > 500 {
		return errors.New("invalid per-request budget or daily cap")
	}
	return nil
}

func canLabel(row *HistoryRow) bool {
	return row.Key != "" && row.Destination == "" && slices.Contains([]string{"pending", "ready", "review"}, row.State)
}
