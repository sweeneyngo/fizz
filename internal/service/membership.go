package service

import (
	. "github.com/sweeneyngo/fizz/internal/domain"
	"strings"
	"time"
)

// Each audit starts at the head. A positive observation from either feed
// invalidates all earlier absence evidence for that post.
type membershipScan struct {
	Started                   time.Time
	Candidates, Seen, Cursors map[string]bool
}

func (h *historyIndex) beginScan(now time.Time) *membershipScan {
	a := &membershipScan{now, map[string]bool{}, map[string]bool{}, map[string]bool{}}
	for _, r := range h.Rows {
		if r.Key == "" {
			a.Candidates[r.Post] = true
		}
	}
	return a
}
func (h *historyIndex) present(id string) {
	if h.Observed == nil {
		h.Observed = map[string]time.Time{}
	}
	h.Observed[id] = time.Now().UTC()
	for _, src := range []string{"likes", "bookmarks"} {
		delete(h.Misses, src+"/"+id)
	}
}
func (h *historyIndex) inactive(r *HistoryRow) bool {
	return r.Destination == "" && r.State != "skipped" && r.State != "expanded" && h.Misses["likes/"+r.Post] >= 2 && h.Misses["bookmarks/"+r.Post] >= 2
}
func (h *historyIndex) finishScan(src string, a *membershipScan) bool {
	if len(a.Seen) == 0 {
		return false
	}
	known, matched := 0, 0
	for id := range a.Candidates {
		if strings.Contains(h.Rows[id+"/"].Sources, src) {
			known++
			if a.Seen[id] {
				matched++
			}
		}
	}
	if matched*2 < known {
		return false
	}
	if h.Misses == nil {
		h.Misses = map[string]int{}
	}
	for id := range a.Candidates {
		if a.Seen[id] || h.Observed[id].After(a.Started) {
			continue
		}
		k := src + "/" + id
		h.Misses[k] = min(2, h.Misses[k]+1)
	}
	return true
}
