package contracts

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/sweeneyngo/fizz/internal/domain"
)

type labelTag struct{ ID, Value string }

var ErrTagConflict = errors.New("conflicting Immich label, existing tags left unchanged")

// Recheck the original checksum, owner and private album before changing
// an asset-wide tag. Never remove an existing label or rename a user's tag.
func (p *Personal) VerifyLabel(c *Client, asset, checksum string, want domain.Label) (bool, error) {
	if !want.Confirmed() || !id.MatchString(asset) || checksum == "" {
		return false, ErrProvider
	}
	if _, err := p.Check(c); err != nil {
		return false, err
	}
	if !p.library {
		ok, e := p.member(c, asset)
		if e != nil || !ok {
			return false, errors.New("asset no longer in Fizz Test")
		}
	}
	var a struct {
		ID, OwnerID, Checksum string
		IsOffline, IsTrashed  *bool
		Tags                  []labelTag
	}
	if p.get(c, "/assets/"+asset, &a) != nil || a.Tags == nil || a.ID != asset || a.OwnerID != p.Owner || a.Checksum != checksum || a.IsOffline == nil || *a.IsOffline || a.IsTrashed == nil || *a.IsTrashed {
		return false, errors.New("asset changed, no tag written")
	}
	found := false
	for _, t := range a.Tags {
		v := domain.Label(strings.ToUpper(t.Value))
		if !v.Confirmed() {
			continue
		}
		if v != want {
			return false, ErrTagConflict
		}
		found = true
	}
	return found, nil
}
func (p *Personal) Tag(c *Client, asset, checksum string, want domain.Label) error {
	if ok, e := p.VerifyLabel(c, asset, checksum, want); e != nil || ok {
		return e
	}
	var tags []labelTag
	if e := p.get(c, "/tags", &tags); e != nil {
		return errors.New("check tag.read")
	}
	var tagID string
	for _, t := range tags {
		if strings.EqualFold(t.Value, string(want)) {
			tagID = t.ID
			break
		}
	}
	if tagID == "" {
		body, _ := json.Marshal(map[string][]string{"tags": {string(want)}})
		var result []labelTag
		if p.call(c, "PUT", "/tags", "application/json", body, &result) != nil || len(result) != 1 || result[0].Value != string(want) {
			return errors.New("check tag.create")
		}
		tagID = result[0].ID
	}
	if !id.MatchString(tagID) {
		return ErrProvider
	}
	if ok, e := p.VerifyLabel(c, asset, checksum, want); e != nil || ok {
		return e
	}
	body, _ := json.Marshal(map[string][]string{"ids": {asset}})
	var result []struct {
		ID      string
		Success bool
	}
	if p.call(c, "PUT", "/tags/"+tagID+"/assets", "application/json", body, &result) != nil || len(result) != 1 || result[0].ID != asset || !result[0].Success {
		return errors.New("check tag.asset and retry")
	}
	ok, e := p.VerifyLabel(c, asset, checksum, want)
	if e != nil {
		return e
	}
	if !ok {
		return errors.New("tag readback failed")
	}
	return nil
}

// VerifiedTrashed only acknowledges a manually removed original. A failed
// GET, lost permissions or an album edit cannot clear a pending alert.
func (p *Personal) VerifiedTrashed(c *Client, asset, checksum string) bool {
	if !id.MatchString(asset) || checksum == "" {
		return false
	}
	if _, e := p.Check(c); e != nil {
		return false
	}
	var a struct {
		ID, OwnerID, Checksum string
		IsTrashed             bool
	}
	return p.get(c, "/assets/"+asset, &a) == nil && a.ID == asset && a.OwnerID == p.Owner && a.Checksum == checksum && a.IsTrashed
}

type immichThumbnail []byte

// Only retrieve the small thumbnail of a verified library copy. Client
// rejects redirects, including a fallback to the original asset.
func (p *Personal) LibraryThumbnail(c *Client, asset, checksum string, label domain.Label) ([]byte, error) {
	if !p.library {
		return nil, ErrProvider
	}
	ok, err := p.VerifyLabel(c, asset, checksum, label)
	if err != nil || !ok {
		return nil, ErrProvider
	}
	var img immichThumbnail
	err = p.get(c, "/assets/"+asset+"/thumbnail?size=thumbnail", &img)
	return img, err
}
