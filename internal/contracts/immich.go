package contracts

import (
	"bytes"
	"crypto/sha1" // Immich checksum field, never used for authorization
	"encoding/base64"
	"encoding/json"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
	"io"
	"mime/multipart"
	"strings"
	"time"
)

const LocalURL = "http://127.0.0.1:12283/api"
const base = "https://immich.invalid/api"

func (m *Immich) RestoreHashes(h map[string]string) { m.hashes = h }

type Immich struct {
	Local bool
	Client
	Key, Owner, AlbumID string
	TagIDs              map[Label]string
	hashes              map[string]string
}

func (m *Immich) request(method, path, kind string, body []byte, out any) error {
	return m.call(method, m.root()+path, kind, "x-api-key", m.Key, body, out)
}
func (m *Immich) root() string {
	root := base
	if m.Local {
		root = LocalURL
	}
	return root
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
	if owner != m.Owner || m.Check() != nil || len(data) == 0 || len(data) > MaxImport {
		return "", ErrAuth
	}
	dataBody, contentType, kind, e := assetBody(data)
	if e != nil {
		return "", e
	}
	var result struct{ ID, Status string }
	if e = m.uploadBody(m.root(), m.Key, contentType, dataBody, &result); e != nil {
		return "", e
	}
	if !id.MatchString(result.ID) || result.Status != "created" && result.Status != "duplicate" {
		return "", ErrProvider
	}
	sum := sha1.Sum(data)
	if m.hashes == nil {
		m.hashes = map[string]string{}
	}
	m.hashes[base64.StdEncoding.EncodeToString(sum[:])] = kind + ":" + providers.Sum(data)
	return result.ID, nil
}
func (m *Immich) Get(asset string) (providers.Asset, bool) {
	var a struct {
		ID, OwnerID, Checksum, Type string
		IsTrashed, IsOffline        *bool
		Tags                        []struct{ ID, Value string }
	}
	var albums []struct{ ID string }
	if !id.MatchString(asset) || m.get("/assets/"+asset, &a) != nil || a.ID != asset || a.OwnerID != m.Owner || a.IsTrashed == nil || *a.IsTrashed || a.IsOffline == nil || *a.IsOffline || m.hashes[a.Checksum] == "" || m.get("/albums?assetId="+asset, &albums) != nil {
		return providers.Asset{}, false
	}
	kind, hash, typed := strings.Cut(m.hashes[a.Checksum], ":")
	if !typed {
		// Early local builds persisted only a PNG or GIF digest.
		hash = kind
		kind = "IMAGE"
		if hash != providers.Sum(providers.Fixture("green")) && hash != providers.Sum(providers.Fixture("gray")) && hash != providers.Sum(providers.Fixture("animation")) {
			return providers.Asset{}, false
		}
	}
	if a.Type != kind {
		return providers.Asset{}, false
	}
	result := providers.Asset{ID: a.ID, Owner: a.OwnerID, Hash: hash}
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

type multipartBody struct {
	io.Reader
	size int64
}

func (c *Client) uploadBody(root, key, ct string, body *multipartBody, out any) error {
	return c.do("POST", root+"/assets", ct, "x-api-key", key, body.Reader, body.size, 5*time.Minute, out)
}
func assetBody(data []byte) (*multipartBody, string, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	stamp := time.Now().UTC().Format(time.RFC3339)
	w.WriteField("fileCreatedAt", stamp)
	w.WriteField("fileModifiedAt", stamp)
	var name string
	kind := "IMAGE"
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		name = "fixture.png"
	case bytes.HasPrefix(data, []byte{255, 216, 255}):
		name = "import.jpg"
	case bytes.HasPrefix(data, []byte("GIF89a")), bytes.HasPrefix(data, []byte("GIF87a")):
		name = "fixture.gif"
	case len(data) >= 12 && string(data[4:8]) == "ftyp":
		name = "fixture.mp4"
		kind = "VIDEO"
	default:
		return nil, "", "", ErrProvider
	}
	_, e := w.CreateFormFile("assetData", name)
	if e != nil {
		return nil, "", "", ErrProvider
	}
	split := buf.Len()
	if w.Close() != nil {
		return nil, "", "", ErrProvider
	}

	b := buf.Bytes()
	stream := io.MultiReader(bytes.NewReader(b[:split]), bytes.NewReader(data), bytes.NewReader(b[split:]))
	return &multipartBody{stream, int64(len(data) + len(b))}, w.FormDataContentType(), kind, nil
}
