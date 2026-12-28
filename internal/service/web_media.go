package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

type posterSource struct {
	owner string
	until time.Time
	file  contracts.XAttachment
}

func canPreview(row *HistoryRow) bool {
	return row != nil && row.Key != "" && slices.Contains([]string{"pending", "review", "ready", "failed", "imported", "duplicate", "skipped", "attention"}, row.State)
}

// The client supplies local row IDs only. Revalidate public ownership and
// attachment identity on X before each approved full preview. Only poster
// lookups can reuse short-lived metadata from the same browser grant.
func (s *Server) webMedia(w http.ResponseWriter, tx *sql.Tx, h *historyIndex, owner, id string, nearby []string, thumbnail bool) {
	row := h.find(id)
	if !canPreview(row) || h.currentSources(row) == "" {
		http.Error(w, "Preview unavailable for this entry.", 409)
		return
	}
	var raw []byte
	var u Account
	if tx.QueryRow("SELECT data FROM users WHERE name='admin'").Scan(&raw) != nil || json.Unmarshal(raw, &u) != nil || u.User != "admin" || !u.Admin || u.Paused {
		http.Error(w, "Mac account unavailable.", 403)
		return
	}
	u.tx = tx
	now := time.Now()
	source := s.browser.posters[id]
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
			rows = append(rows, r)
			if !slices.Contains(ids, r.Post) {
				ids = append(ids, r.Post)
			}
		}
		feature := "Previews"
		if thumbnail {
			feature = "Thumbnails"
		}
		posts, err := s.lookupWithLimits(&u, ids, nil, 1000, 500, feature)
		if errors.Is(err, internal) || tx.Commit() != nil {
			http.Error(w, "Could not save X usage.", 500)
			return
		}
		if errors.Is(err, contracts.ErrAuth) {
			http.Error(w, "Reconnect X before retrying. Your history is still saved.", 409)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		if len(s.browser.posters) > 100 || s.browser.posters == nil {
			s.browser.posters = map[string]posterSource{}
		}
		for _, r := range rows {
			post := posts[r.Post]
			item := posterSource{owner: owner, until: now.Add(10 * time.Minute)}
			if post.State == "public" && post.ID == r.Post {
				for _, f := range post.Files {
					if f.Key == r.Key && f.Kind == r.Kind {
						item.file = f
						break
					}
				}
			}
			s.browser.posters[r.ID] = item
		}
		source = s.browser.posters[id]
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
		data, err = source.file.Thumbnail(s.x.transport)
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
