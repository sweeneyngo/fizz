package contracts

import (
	"crypto/sha1" // Immich wire checksum
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/domain"
)

const PersonalName = "Fizz Test"

type Personal struct {
	library                   bool
	Origin, Key, Owner, Album string
}
type personalAlbum struct {
	ID, AlbumName         string
	Shared, HasSharedLink *bool
	AlbumUsers            []struct {
		Role string
		User struct{ ID string }
	}
	AssetCount int
}

func (a personalAlbum) private(p *Personal) bool {
	return id.MatchString(a.ID) && a.ID == p.Album && a.AlbumName == PersonalName && a.Shared != nil && !*a.Shared && a.HasSharedLink != nil && !*a.HasSharedLink && len(a.AlbumUsers) == 1 && a.AlbumUsers[0].Role == "owner" && a.AlbumUsers[0].User.ID == p.Owner
}
func ValidOrigin(origin string) bool {
	u, e := url.Parse(origin)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && origin == "https://"+u.Host && u.User == nil
}
func (p *Personal) call(c *Client, method, path, kind string, body []byte, out any) error {
	if !ValidOrigin(p.Origin) {
		return ErrAuth
	}
	return c.call(method, p.Origin+"/api"+path, kind, "x-api-key", p.Key, body, out)
}
func (p *Personal) get(c *Client, path string, out any) error {
	return p.call(c, "GET", path, "", nil, out)
}
func (p *Personal) identity(c *Client) error {
	if !ValidOrigin(p.Origin) || p.Key == "" {
		return ErrAuth
	}
	var v struct{ Major int }
	if c.call("GET", p.Origin+"/api/server/version", "", "Accept", "application/json", nil, &v) != nil || v.Major != 4 {
		return errors.New("expected Immich 4, key not sent")
	}
	var me struct{ ID string }
	if p.get(c, "/users/me", &me) != nil || !id.MatchString(me.ID) || p.Owner != "" && p.Owner != me.ID {
		return errors.New("check user.read and account identity")
	}
	p.Owner = me.ID
	return nil
}
func (p *Personal) Create(c *Client) error {
	if p.Album != "" {
		return errors.New("already connected")
	}
	if e := p.identity(c); e != nil {
		return e
	}
	if e := p.Permissions(c, false); e != nil {
		return e
	}
	body, _ := json.Marshal(map[string]string{"albumName": PersonalName})
	var a personalAlbum
	if p.call(c, "POST", "/albums", "application/json", body, &a) != nil || !id.MatchString(a.ID) {
		return errors.New("creation unconfirmed, check Immich before trying again")
	}
	p.Album = a.ID
	if !a.private(p) {
		return errors.New("album created but privacy or ownership unverified")
	}
	return nil
}

// Library keeps the exact verified server and user but never adds to an album.
func (p Personal) Library() *Personal { p.library = true; p.Album = ""; return &p }
func (p *Personal) IsLibrary() bool   { return p.library }
func (p *Personal) Check(c *Client) (int, error) {
	if p.library && id.MatchString(p.Owner) {
		return 0, p.identity(c)
	}
	if !id.MatchString(p.Owner) || !id.MatchString(p.Album) {
		return 0, ErrAuth
	}
	if e := p.identity(c); e != nil {
		return 0, e
	}
	var a personalAlbum
	if p.get(c, "/albums/"+p.Album, &a) != nil || !a.private(p) {
		return 0, errors.New("expected the original private Fizz Test album and owner")
	}
	return a.AssetCount, nil
}
func (p *Personal) member(c *Client, asset string) (bool, error) {
	var list []struct{ ID string }
	if e := p.get(c, "/albums?assetId="+asset, &list); e != nil {
		return false, e
	}
	for _, a := range list {
		if a.ID == p.Album {
			return true, nil
		}
	}
	return false, nil
}

// Never place an existing library duplicate outside the dedicated album.
// An interrupted upload can be resumed only with its recorded asset ID.
func (p *Personal) Send(c *Client, data []byte, asset *string) error {
	return p.send(c, data, asset, nil)
}
func (p *Personal) SendReviewed(c *Client, data []byte, asset *string, created *bool) error {
	*created = *asset != ""
	return p.send(c, data, asset, created)
}
func (p *Personal) send(c *Client, data []byte, asset *string, created *bool) error {
	if len(data) == 0 || len(data) > domain.MaxImport {
		return ErrProvider
	}
	if _, e := p.Check(c); e != nil {
		return e
	}
	body, ct, kind, e := assetBody(data)
	if e != nil {
		return e
	}
	assetID := *asset
	fresh, duplicate := false, false
	if *asset == "" {
		var r struct{ ID, Status string }
		err := c.uploadBody(p.Origin+"/api", p.Key, ct, body, &r)
		if errors.Is(err, ErrTooLarge) {
			return err
		}
		if err != nil || !id.MatchString(r.ID) {
			return errors.New("upload unconfirmed, check Immich timeline")
		}
		assetID = r.ID
		switch r.Status {
		case "created":
			fresh = true
			if created != nil {
				*created = true
			}
			*asset = r.ID
		case "duplicate":
			duplicate = true
			if p.library {
				break
			}
			ok, e := p.member(c, r.ID)
			if e != nil || !ok {
				return errors.New("existing asset outside Fizz Test left untouched")
			}
		default:
			return ErrProvider
		}
	}
	if !id.MatchString(assetID) {
		return ErrProvider
	}
	var a struct {
		ID, OwnerID, Checksum, Type string
		IsTrashed, IsOffline        *bool
	}
	sum := sha1.Sum(data)
	if p.get(c, "/assets/"+assetID, &a) != nil || a.ID != assetID || a.OwnerID != p.Owner || a.Type != kind || a.IsTrashed == nil || *a.IsTrashed || a.IsOffline == nil || *a.IsOffline || a.Checksum != base64.StdEncoding.EncodeToString(sum[:]) {
		return errors.New("cannot verify uploaded asset, check asset.read")
	}
	if _, e = p.Check(c); e != nil {
		return e
	}
	if p.library {
		*asset = assetID
		return nil
	}
	if !fresh {
		ok, e := p.member(c, assetID)
		if duplicate && !ok {
			return errors.New("duplicate no longer in Fizz Test, left untouched")
		}
		if e != nil {
			return e
		}
		if ok {
			*asset = assetID
			return nil
		}
	}
	add, _ := json.Marshal(map[string][]string{"ids": {assetID}})
	var result []struct {
		ID      string
		Success bool
	}
	if p.call(c, "PUT", "/albums/"+p.Album+"/assets", "application/json", add, &result) != nil || len(result) != 1 || !result[0].Success || result[0].ID != assetID {
		return errors.New("upload verified, placement unconfirmed. Check albumAsset.create and retry")
	}
	for _, d := range []time.Duration{0, 100 * time.Millisecond, 400 * time.Millisecond} {
		time.Sleep(d)
		if ok, e := p.member(c, assetID); e == nil && ok {
			_, e = p.Check(c)
			return e
		}
	}
	return errors.New("album membership unverified, retry")
}

func (p *Personal) Permissions(c *Client, tags bool) error {
	var key struct{ Permissions []string }
	if p.get(c, "/api-keys/me", &key) != nil {
		return errors.New("cannot verify API key permissions")
	}
	required := []string{"user.read", "album.create", "album.read", "albumAsset.create", "asset.upload", "asset.read"}
	optional := []string{"tag.read", "tag.create", "tag.asset", "asset.download"}
	if p.library {
		optional = append(optional, "asset.view", "album.create", "album.read", "albumAsset.create")
		required = []string{"user.read", "asset.upload", "asset.read"}
	}
	if tags {
		required = append(required, optional[:3]...)
	}
	for _, perm := range key.Permissions {
		if !slices.Contains(required, perm) && !slices.Contains(optional, perm) {
			reason := "extra permissions enabled"
			if perm == "all" {
				reason = "full access enabled"
			}
			return fmt.Errorf("Immich key has %s. Edit the key, clear Select all, then select only %s and save", reason, strings.Join(required, ", "))
		}
	}
	var missing []string
	for _, perm := range required {
		if !slices.Contains(key.Permissions, perm) {
			missing = append(missing, perm)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing Immich permissions %s", strings.Join(missing, ", "))
	}
	return nil
}
