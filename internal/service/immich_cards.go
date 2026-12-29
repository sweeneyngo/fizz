package service

import (
	"database/sql"
	"strings"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

// A local poster is never an X attachment or authority to transfer a file.
type recoveredCard struct {
	Image        []byte
	Name, Handle string
}

func recoveryKey(v *xCopy, owner string, row *HistoryRow) string {
	if v == nil || !v.Direct || !v.Verified || !v.ActionSince.IsZero() || v.XOwner != owner || row.State != "imported" || v.Post != row.Post || v.Key != row.Key || v.Asset == "" || v.Checksum == "" {
		return ""
	}
	return v.posterKey()
}

func (v *xCopy) posterKey() string {
	return "immich:" + providers.Sum([]byte(strings.Join([]string{v.XOwner, v.Post, v.Key, v.Author, v.Origin, v.Owner, v.Asset, v.Checksum, string(v.Label)}, "\x00")))
}

type BackfillCounts struct{ Stored, Existing, Skipped, Authors, Named int }

// Run offline with the host stopped. The only remote client is Immich.
func (h *OwnerHost) BackfillImmich() (BackfillCounts, error) {
	s := h.server
	var n BackfillCounts
	tx, err := s.db.Begin()
	if err != nil {
		return n, err
	}
	defer tx.Rollback()
	a, err := snapshot(tx, s.x.vault)
	if err != nil || a.Paused {
		return n, invalidBackup
	}
	available, err := savedKeys(tx)
	if err != nil {
		return n, err
	}
	a.History.mergeCopies(a.Copies, a.X.Owner)
	creators := map[string]contracts.XPost{}
	for _, row := range a.History.Rows {
		if row.Key != "" || !available[cardKey(a.X.Owner, row.Post)] {
			continue
		}
		post, e := s.x.savedPost(tx, a.X.Owner, row.Post)
		if e != nil {
			return n, e
		}
		if post.Author != "" && (post.DisplayName != "" || post.Username != "") {
			creators[post.Author] = post
		}
	}
	p := a.Personal.Connection.Library()
	api := &contracts.Client{Transport: s.personalTransport}
	checked := false
	for id, v := range a.Copies {
		row := a.History.row(v.Post, v.Key)
		k := recoveryKey(v, a.X.Owner, row)
		if k == "" || id != v.Post+"/"+v.Key {
			n.Skipped++
			continue
		}
		if available[cardKey(a.X.Owner, v.Post)] || available[k] {
			n.Existing++
			continue
		}
		if !checked {
			if _, e := p.Check(api); e != nil || p.Permissions(api, true) != nil {
				return n, contracts.ErrAuth
			}
			checked = true
		}
		img, e := p.LibraryThumbnail(api, v.Asset, v.Checksum, v.Label)
		if e != nil {
			n.Skipped++
			continue
		}
		post := creators[v.Author]
		if err := s.x.write(tx, k, recoveredCard{img, post.DisplayName, post.Username}); err != nil {
			return n, err
		}
		n.Stored++
		if v.Author != "" {
			n.Authors++
		}
		if post.Username != "" || post.DisplayName != "" {
			n.Named++
		}
	}
	return n, tx.Commit()
}

func (s *Server) recovered(tx *sql.Tx, owner string, row *HistoryRow, v *xCopy) (recoveredCard, error) {
	key := recoveryKey(v, owner, row)
	var card recoveredCard
	if key == "" {
		return card, sql.ErrNoRows
	}
	err := s.x.read(tx, key, &card)
	return card, err
}
