package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

func canPreview(row *HistoryRow) bool {
	return row != nil && row.Key != "" && slices.Contains([]string{"pending", "review", "ready", "failed", "imported", "duplicate", "skipped", "attention"}, row.State)
}

// A card can only use saved metadata. An absent or damaged snapshot must
// never turn a page view, preview or retry into a paid X API call.
func (s *Server) webMedia(w http.ResponseWriter, tx *sql.Tx, h *historyIndex, ledger copyLedger, owner, id string, thumbnail bool) {
	row := h.find(id)
	if !canPreview(row) {
		http.Error(w, "Preview unavailable for this entry.", 409)
		return
	}
	if mediaAccount(w, tx) == nil {
		return
	}
	if thumbnail {
		v := ledger[row.Post+"/"+row.Key]
		card, err := s.recovered(tx, owner, row, v)
		if err == nil {
			w.Header().Set("X-Fizz-Author", url.QueryEscape(v.Author))
			w.Header().Set("X-Fizz-Name", url.QueryEscape(card.Name))
			w.Header().Set("X-Fizz-Handle", url.QueryEscape(card.Handle))
			w.Header().Set("X-Fizz-Text", "")
			w.Header().Set("Content-Type", http.DetectContentType(card.Image))
			w.Write(card.Image)
			return
		}
		if err != sql.ErrNoRows {
			http.Error(w, errMissingCard.Error(), 409)
			return
		}
	}
	if h.currentSources(row) == "" {
		http.Error(w, "Preview unavailable for this entry.", 409)
		return
	}
	post, file, err := s.x.savedAttachment(tx, owner, row)
	if err != nil {
		http.Error(w, errMissingCard.Error(), 409)
		return
	}
	if thumbnail {
		caption := []rune(post.Text)
		w.Header().Set("X-Fizz-Text", url.QueryEscape(string(caption[:min(320, len(caption))])))
		w.Header().Set("X-Fizz-Name", url.QueryEscape(post.DisplayName))
		w.Header().Set("X-Fizz-Handle", url.QueryEscape(post.Username))
	}
	data, err := s.x.savedMedia(tx, owner, row.Post, file, thumbnail)
	if err != nil {
		http.Error(w, actionError(err, "preview"), 502)
		return
	}
	if tx.Commit() != nil {
		http.Error(w, "Couldn’t store media on the Fizz server.", 500)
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

// Only expand current link rows. Never fetch an original or create an import ticket here.
func (s *Server) queueDetails(w http.ResponseWriter, tx *sql.Tx, h *historyIndex, owner string, ledger copyLedger, req uiRequest) {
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
	posts, err := s.importDetails(u, owner, ids, 1000, 500)
	if err == nil {
		h.observe(posts)
		h.mergeCopies(ledger, owner)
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
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("true"))
}

func actionError(err error, action string) string {
	switch {
	case errors.Is(err, errMissingCard), errors.Is(err, errSavedMedia):
		return err.Error()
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
