package contracts

import (
	"bytes"
	"crypto/sha1" // Immich checksum field, never used for authorization
	"encoding/base64"
	"encoding/json"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
	"mime/multipart"
	"time"
)

const base = "https://immich.invalid/api"

type Immich struct {
	Client
	Key, Owner, AlbumID string
	TagIDs              map[Label]string
	hashes              map[string]string
}

func (m *Immich) request(method, path, kind string, body []byte, out any) error {
	return m.call(method, base+path, kind, "x-api-key", m.Key, body, out)
}
func (m *Immich) get(path string, out any) error { return m.request("GET", path, "", nil, out) }
func (m *Immich) Check() error {
	var v struct{ Major int }
	var me struct{ ID string }
	var album struct {
		ID, AlbumName string
		Shared        bool
		AlbumUsers    []struct {
			Role string
			User struct{ ID string }
		}
	}
	if !id.MatchString(m.Owner) || !id.MatchString(m.AlbumID) || m.get("/server/version", &v) != nil || v.Major != 4 {
		return ErrProvider
	}
	if m.get("/users/me", &me) != nil || me.ID != m.Owner {
		return ErrAuth
	}
	if m.get("/albums/"+m.AlbumID, &album) != nil || !album.Shared || album.ID != m.AlbumID || album.AlbumName != providers.Album {
		return ErrAuth
	}
	for _, u := range album.AlbumUsers {
		if u.User.ID == me.ID && (u.Role == "editor" || u.Role == "owner") {
			return nil
		}
	}
	return ErrAuth
}
func (m *Immich) Upload(owner string, data []byte) (string, error) {
	if owner != m.Owner || m.Check() != nil || len(data) == 0 || len(data) > 1<<20 {
		return "", ErrAuth
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	stamp := time.Now().UTC().Format(time.RFC3339)
	w.WriteField("fileCreatedAt", stamp)
	w.WriteField("fileModifiedAt", stamp)
	name := "fixture.png"
	if bytes.HasPrefix(data, []byte("GIF")) {
		name = "fixture.gif"
	}
	part, e := w.CreateFormFile("assetData", name)
	if e != nil {
		return "", ErrProvider
	}
	part.Write(data)
	w.Close()
	var result struct{ ID, Status string }
	if e = m.request("POST", "/assets", w.FormDataContentType(), buf.Bytes(), &result); e != nil {
		return "", e
	}
	if !id.MatchString(result.ID) || result.Status != "created" && result.Status != "duplicate" {
		return "", ErrProvider
	}
	sum := sha1.Sum(data)
	if m.hashes == nil {
		m.hashes = map[string]string{}
	}
	m.hashes[base64.StdEncoding.EncodeToString(sum[:])] = providers.Sum(data)
	return result.ID, nil
}
func (m *Immich) Get(asset string) (providers.Asset, bool) {
	var a struct {
		ID, OwnerID, Checksum string
		IsTrashed, IsOffline  *bool
		Tags                  []struct{ ID, Value string }
	}
	var albums []struct{ ID string }
	if !id.MatchString(asset) || m.get("/assets/"+asset, &a) != nil || a.ID != asset || a.OwnerID != m.Owner || a.IsTrashed == nil || *a.IsTrashed || a.IsOffline == nil || *a.IsOffline || m.hashes[a.Checksum] == "" || m.get("/albums?assetId="+asset, &albums) != nil {
		return providers.Asset{}, false
	}
	result := providers.Asset{ID: a.ID, Owner: a.OwnerID, Hash: m.hashes[a.Checksum]}
	for _, t := range a.Tags {
		l := Label(t.Value)
		if l.Confirmed() {
			if t.ID == "" || m.TagIDs[l] != t.ID || result.Tag != "" && result.Tag != l {
				return providers.Asset{}, false
			}
			result.Tag = l
		}
	}
	for _, album := range albums {
		if album.ID == m.AlbumID {
			result.Album = providers.Album
		}
	}
	return result, true
}
func (m *Immich) add(path, asset string) error {
	data, _ := json.Marshal(map[string][]string{"ids": {asset}})
	var rows []struct {
		ID      string
		Success bool
	}
	if e := m.request("PUT", path, "application/json", data, &rows); e != nil {
		return e
	}
	if len(rows) != 1 || rows[0].ID != asset || !rows[0].Success {
		return ErrProvider
	}
	return nil
}
func (m *Immich) Tag(asset string, l Label) error {
	a, ok := m.Get(asset)
	if !ok || !l.Confirmed() || !id.MatchString(m.TagIDs[l]) || a.Tag != "" && a.Tag != l || m.Check() != nil {
		return ErrAuth
	}
	return m.add("/tags/"+m.TagIDs[l]+"/assets", asset)
}
func (m *Immich) Place(asset, album string) error {
	a, ok := m.Get(asset)
	if !ok || !a.Tag.Confirmed() || album != providers.Album || m.Check() != nil {
		return ErrAuth
	}
	return m.add("/albums/"+m.AlbumID+"/assets", asset)
}

var _ providers.Destination = (*Immich)(nil)
