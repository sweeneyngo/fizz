package localimmich

import (
	"errors"
	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
	"net/http"
)

// Map the Fizz login to the verified Immich UUID only at the boundary.
type Destination struct {
	*contracts.Immich
	login   string
	uploads *int
}

func (c *Config) Destination(name string, uploads *int, hashes map[string]string) *Destination {
	u := c.Users[name]
	api := &contracts.Immich{Client: contracts.Client{Transport: transport}, Local: true, Owner: u.ID, Key: u.Key, AlbumID: c.Album, TagIDs: u.Tags}
	api.RestoreHashes(hashes)
	return &Destination{api, name, uploads}
}

var transport = &http.Transport{MaxIdleConnsPerHost: 2}

func (c *Config) Validate() error {
	if c.Album == "" || c.Users["admin"].ID == c.Users["member"].ID {
		return errors.New("invalid local identities")
	}
	for _, name := range []string{"admin", "member"} {
		u := c.Users[name]
		if u.Key == "" || u.ID == "" || u.Tags[Safe] == "" || u.Tags[Sensitive] == "" || u.Tags[Safe] == u.Tags[Sensitive] {
			return errors.New("incomplete local setup")
		}
	}
	return nil
}
func (d *Destination) Upload(owner string, b []byte) (string, error) {
	if owner != d.login {
		return "", contracts.ErrAuth
	}
	asset, e := d.Immich.Upload(d.Owner, b)
	if e == nil {
		*d.uploads++
	}
	return asset, e
}
func (d *Destination) Get(id string) (providers.Asset, bool) {
	a, ok := d.Immich.Get(id)
	if !ok || a.Owner != d.Owner {
		return providers.Asset{}, false
	}
	a.Owner = d.login
	return a, true
}
