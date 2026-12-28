package providers

import (
	"errors"
	"fmt"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

const Album = "Artwork"

type Asset struct {
	ID, Owner, Hash, Album string
	Tag                    Label
	Trashed                bool
}
type Destination interface {
	Upload(owner string, data []byte) (string, error)
	Get(id string) (Asset, bool)
	Tag(id string, label Label) error
	Place(id, album string) error
}
type Library struct {
	Assets             map[string]Asset
	Uploads            int
	FailTag, FailAlbum bool
}

func (d *Library) Upload(owner string, data []byte) (string, error) {
	if d.Assets == nil {
		d.Assets = map[string]Asset{}
	}
	hash := Sum(data)
	d.Uploads++
	for _, a := range d.Assets {
		if a.Hash == hash && a.Owner == owner {
			return a.ID, nil
		}
	}
	id := fmt.Sprintf("%s-%d", owner, d.Uploads)
	d.Assets[id] = Asset{ID: id, Owner: owner, Hash: hash}
	return id, nil
}
func (d *Library) Get(id string) (Asset, bool) { a, ok := d.Assets[id]; return a, ok }
func (d *Library) Tag(id string, label Label) error {
	a, ok := d.Get(id)
	if !ok || !label.Confirmed() || d.FailTag || a.Tag != "" && a.Tag != label {
		d.FailTag = false
		return errors.New("tag failed or conflicting duplicate")
	}
	a.Tag = label
	d.Assets[id] = a
	return nil
}
func (d *Library) Place(id, album string) error {
	a, ok := d.Get(id)
	if !ok || album != Album || d.FailAlbum || !a.Tag.Confirmed() {
		d.FailAlbum = false
		return errors.New("album placement failed")
	}
	a.Album = album
	d.Assets[id] = a
	return nil
}
