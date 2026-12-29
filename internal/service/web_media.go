package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

type posterSource struct {
	owner              string
	until              time.Time
	file               contracts.XAttachment
	text, name, handle string
	image              []byte
}

func canPreview(row *HistoryRow) bool {
	return row != nil && row.Key != "" && slices.Contains([]string{"pending", "review", "ready", "failed", "imported", "duplicate", "skipped", "attention"}, row.State)
}

// The client supplies local row IDs only. Revalidate public ownership and
// attachment identity on X before each approved full preview. Only poster
// lookups can reuse short-lived metadata from the same browser grant.
func (s *Server) webMedia(w http.ResponseWriter, tx *sql.Tx, a *browserAccess, h *historyIndex, owner, id string, nearby []string, thumbnail bool) {
	row := h.find(id)
	if !canPreview(row) || h.currentSources(row) == "" {
		http.Error(w, "Preview unavailable for this entry.", 409)
		return
	}
	u := mediaAccount(w, tx)
	if u == nil {
		return
	}
	now := time.Now()
	source := a.posters[id]
	if !thumbnail || source.owner != owner || !now.Before(source.until) {
		rows := []*HistoryRow{row}
		ids := []string{row.Post}
		for _, other := range nearby {
			if len(rows) >= 20 {
				break
			}
			r := h.find(other)
			if !canPreview(r) || h.currentSources(r) == "" {
				continue
			}
			if cached := a.posters[r.ID]; cached.owner == owner && now.Before(cached.until) {
				continue
			}
			rows = append(rows, r)
			if !slices.Contains(ids, r.Post) {
				ids = append(ids, r.Post)
			}
		}
		feature := "Previews"
		if thumbnail {
			feature = "Thumbnails"
		}
		posts, err := s.lookupWithLimits(u, ids, nil, 1000, 500, feature)
		if errors.Is(err, internal) || tx.Commit() != nil {
			http.Error(w, "Could not save X usage.", 500)
			return
		}
		if errors.Is(err, contracts.ErrAuth) {
			http.Error(w, "Reconnect X before retrying. Your history is still saved.", 409)
			return
		}
		if err != nil {
			http.Error(w, actionError(err, "inspect"), 409)
			return
		}
		a.remember(owner, rows, posts, now)
		source = a.posters[id]
	} else {
		tx.Rollback()
	}
	if source.file.Key != row.Key || source.file.Kind != row.Kind {
		http.Error(w, "Media no longer available.", 409)
		return
	}
	var data []byte
	var err error
	if thumbnail {
		w.Header().Set("X-Fizz-Text", url.QueryEscape(source.text))
		w.Header().Set("X-Fizz-Name", url.QueryEscape(source.name))
		w.Header().Set("X-Fizz-Handle", url.QueryEscape(source.handle))
		data = source.image
		if data == nil {
			data, err = source.file.Thumbnail(s.x.transport)
			if err == nil {
				a.cacheThumbnail(id, source, data, now)
			}
		}
	} else {
		data, err = source.file.Download(s.x.transport)
	}
	if err != nil {
		http.Error(w, "Media unavailable. Open the original on X.", 502)
		return
	}
	mime := http.DetectContentType(data)
	if !thumbnail && row.Kind != "photo" {
		mime = "video/mp4"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

func mediaAccount(w http.ResponseWriter, tx *sql.Tx) *Account {
	var raw []byte
	var u Account
	if tx.QueryRow("SELECT data FROM users WHERE name='admin'").Scan(&raw) != nil || json.Unmarshal(raw, &u) != nil || u.User != "admin" || !u.Admin || u.Paused {
		http.Error(w, "Mac account unavailable.", 403)
		return nil
	}
	u.tx = tx
	return &u
}

func (a *browserAccess) remember(owner string, rows []*HistoryRow, posts map[string]contracts.XPost, now time.Time) {
	if len(a.posters) > 100 || a.posters == nil {
		a.posters = map[string]posterSource{}
	}
	for _, r := range rows {
		post := posts[r.Post]
		item := posterSource{owner: owner, until: now.Add(10 * time.Minute)}
		if post.State == "public" && post.ID == r.Post {
			for _, f := range post.Files {
				if f.Key == r.Key && f.Kind == r.Kind {
					item.file = f
					item.name, item.handle = post.DisplayName, post.Username
					caption := []rune(post.Text)
					item.text = string(caption[:min(320, len(caption))])
					break
				}
			}
		}
		a.posters[r.ID] = item
	}
}

// Only expand current link rows. Never fetch an original or create an import ticket here.
func (s *Server) queueDetails(w http.ResponseWriter, tx *sql.Tx, a *browserAccess, h *historyIndex, owner string, ledger copyLedger, req uiRequest) {
	var ids []string
	for _, id := range append([]string{req.ID}, req.Nearby...) {
		row := h.find(id)
		if row == nil || row.Key != "" || row.State != "indexed" || h.currentSources(row) == "" || slices.Contains(ids, row.Post) {
			if len(ids) == 0 {
				http.Error(w, "This item changed. Reload the queue.", 409)
				return
			}
			continue
		}
		ids = append(ids, row.Post)
		if len(ids) == 5 {
			break
		}
	}
	u := mediaAccount(w, tx)
	if u == nil {
		return
	}
	now := time.Now()
	posts, err := s.lookupWithLimits(u, ids, nil, 1000, 500, lookupFeature("inspect"))
	var rows []*HistoryRow
	if err == nil {
		h.observe(posts)
		h.mergeCopies(ledger, owner)
		for _, post := range posts {
			for _, file := range post.Files {
				rows = append(rows, h.row(post.ID, file.Key))
			}
		}
		if s.x.write(tx, historyKey("admin", owner), h) != nil {
			err = internal
		}
	}
	if errors.Is(err, internal) || tx.Commit() != nil {
		http.Error(w, "Couldn’t save the queue. Reload to try again.", 500)
		return
	}
	if err != nil {
		http.Error(w, actionError(err, "inspect"), 409)
		return
	}
	a.remember(owner, rows, posts, now)
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("true"))
}

func actionError(err error, action string) string {
	switch {
	case errors.Is(err, contracts.ErrAuth), errors.Is(err, notConnected):
		return "Reconnect X, then try again."
	case errors.Is(err, contracts.ErrRate):
		return "X is limiting requests. Try again later."
	case errors.Is(err, exhausted):
		return "Fizz reached its monthly X limit. Check Usage for details."
	case errors.Is(err, dayFull):
		return "Fizz reached its daily X limit. Try again tomorrow."
	}
	switch action {
	case "refresh", "recent":
		return "Couldn’t refresh your links. Your previous queue is still available."
	case "inspect":
		return "Couldn’t load post details from X. Try again later."
	case "resolve", "import", "retry":
		return "Couldn’t finish saving to Immich. Check the item’s history before retrying."
	}
	return "Couldn’t update this item. Reload and try again."
}

// Keep at most 4 MiB of small posters in the grant. Reuse neither originals
// nor an expired source check. Dropping bytes keeps the metadata reusable.
func (a *browserAccess) cacheThumbnail(id string, source posterSource, data []byte, now time.Time) {
	total := len(data)
	for key, p := range a.posters {
		if !now.Before(p.until) {
			delete(a.posters, key)
			continue
		}
		if total+len(p.image) > 4<<20 {
			p.image = nil
			a.posters[key] = p
		}
		total += len(p.image)
	}
	source.image = data
	a.posters[id] = source
}
