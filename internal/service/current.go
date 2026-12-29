package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

// Current is nil until the first complete refresh. History rows keep their
// original decisions and all sources, including after a post leaves X.
func (h *historyIndex) currentSources(row *HistoryRow) string {
	if h.Current == nil {
		if h.Misses["likes/"+row.Post] >= 2 && h.Misses["bookmarks/"+row.Post] >= 2 {
			return ""
		}
		return row.Sources
	}
	return h.Current[row.Post]
}

func (h *historyIndex) liveLinks(src string, ids []string) {
	h.discover(src, ids)
	if h.Current == nil {
		return
	}
	for _, id := range ids {
		if h.Current[id] == "" {
			h.Current[id] = src
		} else if h.Current[id] != src {
			h.Current[id] = "likes+bookmarks"
		}
	}
}

// Stage both feeds before replacing membership. Commit request reservations
// and rotated tokens even when a later page fails.
func (x *liveX) refresh(u *Account, c Command, r *xRecord, h *historyIndex, out *Response) error {
	if c.Source != "" {
		return errors.New("refresh checks both feeds")
	}
	var client string
	if x.read(u.tx, "client", &client) != nil {
		return internal
	}
	if time.Now().Before(r.RetryAt) {
		return contracts.ErrRate
	}
	deadline := time.Now().Add(6 * time.Minute)
	api := x.client(u.tx, u.User, client, r)
	quick := c.Value == "recent" && h.Current != nil
	partial := false
	textOnly := map[string]bool{}
	feeds := map[string][]string{}
	window := map[string][]string{}
	more := map[string]string{}
	sources := []string{"likes", "bookmarks"}
	for _, src := range sources {
		cursor := ""
		visited, seen := map[string]bool{}, map[string]bool{}
		for {
			now := time.Now().UTC()
			if now.After(deadline) {
				return errors.New("refresh timed out, current queue unchanged")
			}
			r.Budget.rollover(now)
			if day := now.Format(time.DateOnly); r.Day != day {
				r.Day = day
				r.Pages = 0
			}
			if r.Pages >= c.DayLimit {
				return dayFull
			}
			if r.Budget.ReservedCents+pageCents > c.BudgetCents {
				return exhausted
			}
			r.Pages++
			r.Budget.reserve("Refresh · "+src, pageCents, now)
			ids, next, err := api.MembershipPage(src, cursor, textOnly)
			r.RetryAt = api.RetryAt
			if errors.Is(err, contracts.ErrAuth) {
				r.Token = contracts.Tokens{}
			}
			if x.write(u.tx, u.User, r) != nil {
				return internal
			}
			if err != nil {
				return err
			}
			if cursor == "" {
				window[src] = ids
				more[src] = next
			}
			for _, id := range ids {
				if !seen[id] {
					feeds[src] = append(feeds[src], id)
					seen[id] = true
				}
			}
			if next == "" {
				break
			}
			if visited[next] || len(ids) == 0 {
				return errors.New("incomplete feed, current queue unchanged")
			}
			visited[next] = true
			// Finish the entire boundary page. Never infer removals from a partial scan.
			if quick && slices.ContainsFunc(ids, func(id string) bool {
				return slices.Contains(r.IDs[src], id) && strings.Contains(h.Current[id], src)
			}) {
				partial = true
				break
			}
			cursor = next
		}
	}
	if !partial {
		h.Current = map[string]string{}
		h.Refreshed = time.Now().UTC()
		h.Misses = nil
	}
	for _, src := range sources {
		if !partial && len(feeds[src]) <= 10 {
			window[src] = feeds[src]
			more[src] = ""
		}
		h.liveLinks(src, feeds[src])
		delete(h.LastError, src)
		if !partial && r.Daily != nil {
			task := r.Daily.Tasks[src]
			task.Scan = nil
			task.Cursor = ""
		}
	}
	for id, plain := range textOnly {
		row := h.row(id, "")
		if plain && row.State == "indexed" {
			setState(row, "no-media", "No direct attachment")
		}
		if !plain && row.State == "no-media" {
			setState(row, "indexed", "Check for attachments")
		}
	}
	r.IDs, r.Next, r.Updated = window, more, time.Now().UTC()
	if x.write(u.tx, u.User, r) != nil {
		return internal
	}
	out.Message = fmt.Sprintf("Current membership updated. %d unique posts · %d likes · %d bookmarks. History retained.", len(h.Current), len(feeds["likes"]), len(feeds["bookmarks"]))
	return nil
}

func (h *historyIndex) removeSource(src, id string) {
	if h.Current == nil {
		return
	}
	remaining := strings.Trim(strings.ReplaceAll(h.Current[id], src, ""), "+")
	if remaining == "" {
		delete(h.Current, id)
	} else {
		h.Current[id] = remaining
	}
}
