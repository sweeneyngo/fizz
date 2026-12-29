package service

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

func historyOp(op string) bool {
	switch op {
	case "recent", "refresh", "current", "inbox", "history", "queue", "review", "detail", "backfill", "inspect", "assess", "import", "retry", "resolve", "skip", "reopen":
		return true
	}
	return false
}

// One sealed index per local and remote owner. Feed refreshes never replace
// the older-page checkpoints. Only IDs, decisions and outcomes are retained.
type historyIndex struct {
	newIDs    bool
	Current   map[string]string
	Refreshed time.Time
	Seeded    bool
	Observed  map[string]time.Time
	Misses    map[string]int
	Focus     map[string]string
	Folders   []string
	Rows      map[string]*HistoryRow
	Next      map[string]string
	Seen      map[string]bool
	Digests   map[string]string
	LastError map[string]string
}

func historyKey(actor, owner string) string {
	return "history:" + actor + ":" + providers.Sum([]byte(owner))
}
func (x *liveX) index(tx *sql.Tx, actor string, r *xRecord) (*historyIndex, error) {
	h := &historyIndex{Digests: map[string]string{}, Rows: map[string]*HistoryRow{}, Next: map[string]string{}, Seen: map[string]bool{}, LastError: map[string]string{}}
	if r.Owner == "" {
		return nil, notConnected
	}
	if e := x.read(tx, historyKey(actor, r.Owner), h); e != nil && e != sql.ErrNoRows {
		return nil, internal
	}
	if h.Seeded {
		return h, nil
	}
	h.Seeded = true
	for source, ids := range r.IDs {
		h.discover(source, ids)
		if _, ok := h.Next[source]; !ok {
			h.Next[source] = r.Next[source]
		}
	}
	return h, nil
}
func setState(row *HistoryRow, state, reason string) {
	if row.State == state && row.Reason == reason {
		return
	}
	row.State = state
	row.Reason = reason
	row.Events = append(row.Events, HistoryEvent{At: time.Now().UTC(), State: state, Reason: reason})
}
func (h *historyIndex) row(post, key string) *HistoryRow {
	id := post + "/" + key
	if h.Rows[id] == nil {
		h.newIDs = true
		r := &HistoryRow{ID: token()[:16], Post: post, Key: key}
		if key != "" {
			r.Sources = h.row(post, "").Sources
		}
		h.Rows[id] = r
	}
	return h.Rows[id]
}
func (h *historyIndex) discover(source string, ids []string) {
	for _, id := range ids {
		h.present(id)
		p := h.row(id, "")
		if p.State == "" {
			setState(p, "indexed", "Link only. Inspect to check attachments.")
		}
		if p.Sources == "" {
			p.Sources = source
		} else if !strings.Contains(p.Sources, source) {
			for _, r := range h.Rows {
				if r.Post == id {
					r.Sources = "likes+bookmarks"
				}
			}
		}
	}
}
func (h *historyIndex) find(id string) *HistoryRow {
	for _, r := range h.Rows {
		if id != "" && r.ID == id {
			return r
		}
	}
	return nil
}
func (h *historyIndex) mergeCopies(ledger copyLedger, owner string) {
	for _, v := range ledger {
		if v.XOwner != owner {
			continue
		}
		p := h.row(v.Post, "")
		if p.State == "" {
			setState(p, "indexed", "Tracked source. Inspect for other attachments.")
		}
		r := h.row(v.Post, v.Key)
		r.Label = v.Label
		r.Model = v.Model
		r.Destination = "Fizz Test"
		if v.Direct {
			r.Destination = "library"
		}
		switch {
		case !v.ActionSince.IsZero():
			setState(r, "attention", v.Status)
		case v.Verified && r.State != "attention":
			setState(r, "imported", "Checksum and label verified")
		case !v.Verified && r.State != "failed":
			setState(r, "failed", "Incomplete upload or tag. Retry.")
		}
	}
}
func (h *historyIndex) observe(posts map[string]contracts.XPost) {
	for id, p := range posts {
		parent := h.row(id, "")
		keys := map[string]bool{}
		if parent.State == "skipped" {
			continue
		}
		if p.State == "public" {
			setState(parent, "expanded", "Attachments listed individually")
			for _, f := range p.Files {
				keys[f.Key] = true
				r := h.row(id, f.Key)
				r.Kind = f.Kind
				switch r.State {
				case "", "unavailable", "restricted":
					setState(r, "pending", "Awaiting individual approval")
				}
			}
		} else {
			state, reason := p.State, "Source unavailable or changed"
			switch state {
			case "no-media":
				reason = "No direct attachment"
			case "restricted":
				reason = "Private or withheld"
			case "reference":
				reason = "Repost or quote"
			case "unknown":
				state = "failed"
				reason = "Incomplete metadata. Retry inspection."
			}
			if parent.State != "skipped" {
				setState(parent, state, reason)
			}
		}
		for _, r := range h.Rows {
			if r.Post != id || r.Key == "" || keys[r.Key] || p.State == "unknown" || r.State == "skipped" || r.State == "duplicate" {
				continue
			}
			if r.Destination != "" {
				setState(r, "attention", "Recheck tracked source")
			} else {
				setState(r, "unavailable", "Attachment no longer eligible")
			}
		}
	}
}

func (h *historyIndex) report(c Command, out *Response) error {
	if c.Page < 0 || c.Page > 1000000 {
		return errors.New("invalid page")
	}
	result := &HistoryReport{Counts: map[string]int{}, More: map[string]bool{}}
	out.History = result
	for _, source := range []string{"likes", "bookmarks"} {
		next, ok := h.Next[source]
		result.More[source] = !ok || next != ""
	}
	if _, ok := h.Next["folders"]; ok {
		result.More["folders"] = len(h.Folders) > 0 || h.Next["folders"] != ""
	}
	var rows []HistoryRow
	live := c.Value == "current" || c.Value == "queue" || c.Value == "inbox" || c.Value == "review"
	if live && h.Current != nil {
		result.More = map[string]bool{}
	}
	if c.Value == "current" && h.Current == nil {
		return errors.New("run x refresh --confirm first")
	}
	for _, original := range h.Rows {
		copy := *original
		r := &copy
		r.CurrentSources = h.currentSources(original)
		if live {
			if h.inactive(original) {
				continue
			}
			r.Sources = r.CurrentSources
		}
		if r.Key == "" {
			result.Posts++
			if strings.Contains(r.Sources, "likes") {
				result.Likes++
			}
			if strings.Contains(r.Sources, "bookmarks") {
				result.Bookmarks++
			}
		}
		if r.State != "expanded" {
			result.Counts[r.State]++
		}
		if c.Value == "detail" {
			if r.ID != c.ID {
				continue
			}
		} else {
			if r.State == "expanded" || !strings.Contains(r.Sources, c.Source) {
				continue
			}
			if c.Status == "inactive" {
				if live || !h.inactive(r) {
					continue
				}
			} else if c.Status != "" && c.Status != r.State {
				continue
			}
			if c.Value == "review" && r.State != "review" {
				continue
			}
			if (c.Value == "queue" || c.Value == "inbox") && !queueState(r.State) {
				continue
			}
		}
		row := *r
		if c.Value != "detail" {
			row.Events = nil
		}
		rows = append(rows, row)
	}
	if c.Value == "detail" && len(rows) == 0 {
		return errors.New("unknown history ID")
	}
	before := func(a, b HistoryRow) bool {
		if a.Post == b.Post {
			return a.Key < b.Key
		}
		if len(a.Post) != len(b.Post) {
			return len(a.Post) > len(b.Post)
		}
		return a.Post > b.Post
	}
	sort.Slice(rows, func(i, j int) bool { return before(rows[i], rows[j]) })
	result.Matches = len(rows)
	if c.Value == "web-snapshot" {
		result.Rows = rows
		return nil
	}
	if c.Value == "inbox" {
		if len(rows) == 0 {
			out.Message = "Queue empty."
			return nil
		}
		if h.Focus == nil {
			h.Focus = map[string]string{}
		}
		key := c.Source + "/" + c.Status
		id := h.Focus[key]
		if c.ID != "" {
			id = c.ID
		}
		i := 0
		if old := h.find(id); old != nil {
			for n, row := range rows {
				if !before(row, *old) {
					i = n
					break
				}
			}
		}
		switch c.File {
		case "next":
			i = (i + 1) % len(rows)
		case "prev":
			i = (i + len(rows) - 1) % len(rows)
		case "first":
			i = 0
		}
		h.Focus[key] = rows[i].ID
		result.Position = i + 1
		result.Rows = []HistoryRow{rows[i]}
		return nil
	}

	start := (max(1, c.Page) - 1) * 50
	if start < len(rows) {
		result.Rows = rows[start:min(start+50, len(rows))]
	}
	var b strings.Builder
	if live && h.Current != nil {
		fmt.Fprintf(&b, "Current (last full refresh %s) · ", h.Refreshed.Local().Format(time.RFC3339))
	} else if live {
		b.WriteString("Saved links (run x refresh --confirm) · ")
	}
	fmt.Fprintf(&b, "%d unique posts · %d likes · %d bookmarks\n", result.Posts, result.Likes, result.Bookmarks)
	var states []string
	for state := range result.Counts {
		states = append(states, state)
	}
	sort.Strings(states)
	for _, state := range states {
		fmt.Fprintf(&b, "%s %d   ", state, result.Counts[state])
	}
	b.WriteString("\n")
	for _, source := range []string{"likes", "bookmarks"} {
		if live && h.Current != nil {
			break
		}
		status := "no next page returned"
		if result.More[source] {
			status = "more available"
		}
		if h.LastError[source] != "" {
			status = h.LastError[source]
		}
		fmt.Fprintf(&b, "%s  %s\n", source, status)
	}
	fmt.Fprintf(&b, "%d matches · page %d of %d\n", len(rows), max(c.Page, 1), max(1, (len(rows)+49)/50))
	if len(result.Rows) > 0 {
		b.WriteString("ID                STATE        SOURCE           TYPE         OUTCOME\n")
	}
	for _, r := range result.Rows {
		label := string(r.Label)
		if r.State == "review" || r.Label == Review {
			label = ""
		}
		fmt.Fprintf(&b, "%s  %-12s %-16s %-12s %s\n", r.ID, r.State, r.Sources, r.Kind, strings.TrimSpace(label+" "+r.Destination+" "+r.Reason))
		if c.Value == "detail" && h.Current != nil {
			current := r.CurrentSources
			if current == "" {
				current = "none"
			}
			fmt.Fprintln(&b, "Current sources", current)
		}
		if c.Value == "detail" {
			fmt.Fprintf(&b, "https://x.com/i/web/status/%s  media %s  attempts %d  %s\n", r.Post, r.Key, r.Attempts, r.Model)
			if r.Risk != nil {
				fmt.Fprintf(&b, "Risk %.1f%%\n", *r.Risk*100)
			}
			for _, e := range r.Events {
				fmt.Fprintf(&b, "%s  %s  %s\n", e.At.Format(time.RFC3339), e.State, e.Reason)
			}
		}
	}
	out.Message = strings.TrimSpace(b.String())
	return nil
}

func queueState(state string) bool {
	switch state {
	case "indexed", "pending", "review", "attention", "failed", "ready":
		return true
	}
	return false
}
