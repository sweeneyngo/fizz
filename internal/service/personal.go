package service

import (
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

type personalRecord struct {
	Connection contracts.Personal
	Pending    map[string]string
	Tagging    bool
	Checksums  map[string]string
}

const personalPurpose = "private-immich-v1"

func (s *Server) EnablePersonal(key []byte) error {
	v, e := contracts.NewVault(key)
	if e != nil {
		return e
	}
	s.personalVault = &v
	s.personalTransport = &http.Transport{IdleConnTimeout: 30 * time.Second}
	return nil
}
func (s *Server) personalCommand(u *Account, c Command, out *Response) error {
	if s.personalVault == nil || u.User != "admin" || !u.Admin || c.All || c.DryRun {
		return errors.New("requires Mac admin")
	}
	if c.Value != "status" && !c.Confirm {
		return errors.New("personal destination requires --confirm")
	}
	var r personalRecord
	connected := len(u.PersonalSeal) > 0
	if connected && s.personalVault.Decode(u.User, personalPurpose, u.PersonalSeal, &r) != nil {
		return internal
	}
	if c.Value == "disconnect" {
		if s.x != nil {
			s.x.candidates = nil
		}
		u.PersonalSeal = nil
		out.Message = "Local grant cleared. Revoke the key in Immich. No remote changes."
		return nil
	}
	if u.Paused {
		return errors.New("account paused")
	}
	api := &contracts.Client{Transport: s.personalTransport}
	p := &r.Connection
	save := func() { u.PersonalSeal = s.personalVault.Seal(u.User, personalPurpose, r) }
	if c.Value == "connect" {
		if connected {
			return errors.New("already connected, use personal status")
		}
		p.Origin = c.Source
		p.Key = c.PersonalKey
		if s.x != nil {
			ledger, e := s.x.ledger(u)
			if e != nil {
				return e
			}
			for _, v := range ledger {
				if p.Origin != v.Origin || p.Owner != "" && p.Owner != v.Owner || !v.Direct && p.Album != "" && p.Album != v.Album {
					return errors.New("reconnect the original private Immich destination")
				}
				p.Owner = v.Owner
				if !v.Direct {
					p.Album = v.Album
				}
			}
		}
		if p.Album != "" {
			if _, e := p.Check(api); e != nil {
				return e
			}
			if e := p.Permissions(api, false); e != nil {
				return e
			}
		} else if e := p.Create(api); e != nil {
			if p.Album != "" {
				save()
			}
			return e
		}
		save()
	} else if !connected {
		return errors.New("run personal connect first")
	}
	switch c.Value {
	case "x-import", "x-reconcile", "x-long", "x-verify":
		return s.xTransfer(u, c, out, &r, api)
	case "x-scan":
		return s.scanX(u, p, out)
	case "tags":
		if c.Enabled == c.Disabled {
			return errors.New("choose --enabled or --disabled")
		}
		if c.Enabled {
			if _, e := p.Check(api); e != nil {
				return e
			}
			if e := p.Permissions(api, true); e != nil {
				return e
			}
		}
		r.Tagging = c.Enabled
		save()
		out.Message = fmt.Sprintf("Tag new personal uploads: %t", r.Tagging)
	case "tag":
		i := u.Queue[c.ID]
		if i == nil || i.Owner != u.User || i.Import == nil || i.State != Complete || !i.Ready() || len(i.Files) != 1 || !i.Files[0].Verified || r.Checksums[i.Files[0].Asset] == "" {
			return errors.New("select a verified Fizz-created upload")
		}
		if err := applyTag(p, api, &r, i); err != nil {
			return err
		}
		out.Message = "Immich label verified"
	case "connect", "status":
		n, e := p.Check(api)
		if e != nil {
			return e
		}
		out.Message = fmt.Sprintf("Private Fizz Test album verified (%d assets) %s/albums/%s", n, p.Origin, p.Album) + fmt.Sprintf("  tagging=%t", r.Tagging)
	case "test", "upload":
		var data []byte
		var i *Item
		if c.Value == "test" {
			data = providers.Fixture("landscape")
		} else {
			i = u.Queue[c.ID]
			if i == nil || i.Owner != u.User || i.Import == nil || i.Import.Queued || i.State != Pending || len(i.Files) != 1 || !i.Ready() || i.Files[0].Asset != "" {
				return errors.New("choose one unqueued, reviewed manual import")
			}
			if u.tx.QueryRow("SELECT body FROM staged WHERE owner=? AND id=?", u.User, i.ID).Scan(&data) != nil || providers.Sum(data) != i.Files[0].Checksum {
				return internal
			}
		}
		sum := providers.Sum(data)
		if r.Pending == nil {
			r.Pending = map[string]string{}
		}
		asset := r.Pending[sum]
		var created bool
		if i != nil && r.Tagging {
			if e := p.Permissions(api, true); e != nil {
				return e
			}
		}
		e := p.SendReviewed(api, data, &asset, &created)
		if e != nil {
			if asset != "" {
				r.Pending[sum] = asset
				save()
			}
			return e
		}
		delete(r.Pending, sum)
		save()
		if i != nil {
			i.Actor = u.User
			i.Attempts++
			i.Files[0].Asset = asset
			i.Files[0].Verified = true
			if !i.Move(Approved) || !i.Move(Verified) || !i.Move(Complete) {
				return internal
			}
			i.URL = p.Origin + "/albums/" + p.Album
			if created {
				if r.Checksums == nil {
					r.Checksums = map[string]string{}
				}
				digest := sha1.Sum(data)
				r.Checksums[asset] = base64.StdEncoding.EncodeToString(digest[:])
				save()
			}
			if e := u.drop(i); e != nil {
				return e
			}
			if r.Tagging {
				if !created {
					out.Message = "Duplicate verified in Fizz Test. Existing tags left unchanged."
					return nil
				}
				if err := applyTag(p, api, &r, i); err != nil {
					return err
				}
				out.Message = fmt.Sprintf("Verified upload, private album and %s tag.", i.Files[0].Effective())
				return nil
			}
		}
		out.Message = "Original checksum and private Fizz Test membership verified."
	default:
		return errors.New("use personal connect, status, test, upload, tags, tag or disconnect")
	}
	return nil
}

func applyTag(p *contracts.Personal, api *contracts.Client, r *personalRecord, i *Item) error {
	f := i.Files[0]
	if e := p.Tag(api, f.Asset, r.Checksums[f.Asset], f.Effective()); e != nil {
		i.Error = "Upload complete. Retry personal tag " + i.ID + " --confirm. " + e.Error()
		return errors.New(i.Error)
	}
	i.Error = ""
	return nil
}
