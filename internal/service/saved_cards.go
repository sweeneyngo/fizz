package service

import (
	"database/sql"
	"errors"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

var errMissingCard = errors.New("No saved details for this item. Fizz didn’t request it again.")
var errSavedMedia = errors.New("The saved media link didn’t work. Fizz didn’t request new post details.")

func cardKey(owner, id string) string { return "card:" + providers.Sum([]byte(owner+"/"+id)) }

func (x *liveX) savedPost(tx *sql.Tx, owner, id string) (contracts.XPost, error) {
	var stored contracts.SavedPost
	if err := x.read(tx, cardKey(owner, id), &stored); err != nil {
		return contracts.XPost{}, err
	}
	post, err := stored.Restore()
	if err != nil || post.ID != id {
		return contracts.XPost{}, internal
	}
	return post, nil
}
func (x *liveX) savedAttachment(tx *sql.Tx, owner string, row *HistoryRow) (contracts.XPost, contracts.XAttachment, error) {
	if row.State == "attention" && row.Reason != "check-destination" {
		return contracts.XPost{}, contracts.XAttachment{}, errMissingCard
	}
	post, err := x.savedPost(tx, owner, row.Post)
	if err == nil {
		for _, file := range post.Files {
			if file.Key == row.Key && file.Kind == row.Kind {
				return post, file, nil
			}
		}
	}
	return contracts.XPost{}, contracts.XAttachment{}, errMissingCard
}

// Only discovery can buy post details. Split mixed batches before reserving
// credits. SQL and decryption errors fail closed rather than causing a refetch.
func (s *Server) importDetails(u *Account, owner string, ids []string, limit, pages int) (map[string]contracts.XPost, error) {
	if ids == nil {
		var r xRecord
		if s.x.read(u.tx, u.User, &r) != nil || r.Owner != owner {
			return nil, internal
		}
		for _, list := range r.IDs {
			ids = append(ids, list...)
		}
	}
	result := map[string]contracts.XPost{}
	var missing []string
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		p, err := s.x.savedPost(u.tx, owner, id)
		if err == sql.ErrNoRows {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			return nil, internal
		}
		result[id] = p
	}
	if len(missing) == 0 {
		return result, nil
	}
	posts, err := s.lookupWithLimits(u, missing, nil, limit, pages, lookupFeature("inspect"))
	if err != nil {
		return nil, err
	}
	for id, post := range posts {
		if post.State == "public" && s.x.write(u.tx, cardKey(owner, id), post.Snapshot()) != nil {
			return nil, internal
		}
		result[id] = post
	}
	return result, nil
}

// A first approved original and a small poster have independent keys. Never
// return a full file for a thumbnail or use stored bytes across X owners.
func (x *liveX) savedMedia(tx *sql.Tx, owner, id string, file contracts.XAttachment, thumb bool) ([]byte, error) {
	kind := "original"
	if thumb {
		kind = "thumbnail"
	}
	key := cardKey(owner, id) + ":" + kind + ":" + providers.Sum([]byte(file.Key))
	var encrypted []byte
	err := tx.QueryRow("SELECT sealed FROM x_private WHERE name=?", key).Scan(&encrypted)
	if err == nil {
		data, err := x.vault.OpenBytes(key, "x-media-v1", encrypted)
		if err != nil {
			return nil, internal
		}
		return data, nil
	}
	if err != sql.ErrNoRows {
		return nil, internal
	}
	var data []byte
	if thumb {
		data, err = file.Thumbnail(x.transport)
	} else {
		data, err = file.Download(x.transport)
	}
	if err != nil {
		return nil, errSavedMedia
	}
	if _, err = tx.Exec("INSERT INTO x_private(name,sealed) VALUES(?,?)", key, x.vault.SealBytes(key, "x-media-v1", data)); err != nil {
		return nil, internal
	}
	return data, nil
}

// Read only the index, never the media blobs, when building a queue snapshot.
func savedKeys(tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.Query("SELECT name FROM x_private WHERE (name GLOB 'card:*' AND name NOT GLOB 'card:*:*') OR name GLOB 'immich:*'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys[key] = true
	}
	return keys, rows.Err()
}
