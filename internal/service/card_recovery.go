package service

import (
	"database/sql"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

// Keep archive keys logical. Only the active owner's history and copy ledger
// can select records. Never scan other tenants or archive full originals.
type cardArchive struct {
	Posts     map[string]contracts.SavedPost
	Posters   map[string][]byte
	Recovered map[string]recoveredCard
}

func (a *ownerArchive) readCards(tx *sql.Tx, v contracts.Vault) error {
	x := liveX{vault: v}
	owner := a.X.Owner
	available, err := savedKeys(tx)
	if err != nil {
		return err
	}
	var cards cardArchive
	for _, row := range a.History.Rows {
		if row == nil {
			return invalidBackup
		}
		id := row.Post
		if _, ok := cards.Posts[id]; ok || !available[cardKey(owner, id)] {
			continue
		}
		var post contracts.SavedPost
		if x.read(tx, cardKey(owner, id), &post) != nil || post.ID != id {
			return invalidBackup
		}
		if _, err := post.Restore(); err != nil {
			return invalidBackup
		}
		if cards.Posts == nil {
			cards.Posts = make(map[string]contracts.SavedPost)
		}
		cards.Posts[id] = post
		for _, file := range post.Files {
			image, err := x.localMedia(tx, mediaKey(owner, id, file.Key, true))
			if err == sql.ErrNoRows {
				continue
			}
			if err != nil || len(image) == 0 {
				return invalidBackup
			}
			if cards.Posters == nil {
				cards.Posters = make(map[string][]byte)
			}
			cards.Posters[id+"/"+file.Key] = image
		}
	}
	for id, copy := range a.Copies {
		key := copy.posterKey()
		if !available[key] {
			continue
		}
		var card recoveredCard
		if x.read(tx, key, &card) != nil || len(card.Image) == 0 {
			return invalidBackup
		}
		if cards.Recovered == nil {
			cards.Recovered = make(map[string]recoveredCard)
		}
		cards.Recovered[id] = card
	}
	a.Cards = cards
	return nil
}

func (a *ownerArchive) writeCards(tx *sql.Tx, x *liveX) error {
	owner := a.X.Owner
	for id, post := range a.Cards.Posts {
		if x.write(tx, cardKey(owner, id), post) != nil {
			return invalidBackup
		}
		for _, file := range post.Files {
			if image, ok := a.Cards.Posters[id+"/"+file.Key]; ok {
				if err := x.storeMedia(tx, mediaKey(owner, id, file.Key, true), image); err != nil {
					return err
				}
			}
		}
	}
	for id, card := range a.Cards.Recovered {
		copy := a.Copies[id]
		if copy == nil || x.write(tx, copy.posterKey(), card) != nil {
			return invalidBackup
		}
	}
	return nil
}
