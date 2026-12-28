package service

import (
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
		if e := p.Create(api); e != nil {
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
	case "connect", "status":
		n, e := p.Check(api)
		if e != nil {
			return e
		}
		out.Message = fmt.Sprintf("Private Fizz Test album verified (%d assets) %s/albums/%s", n, p.Origin, p.Album)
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
		e := p.Send(api, data, &asset)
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
			if e := u.drop(i); e != nil {
				return e
			}
		}
		out.Message = "Original checksum and private Fizz Test membership verified."
	default:
		return errors.New("use personal connect, status, test, upload or disconnect")
	}
	return nil
}
