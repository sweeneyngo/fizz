package service

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

var reconnectFailed = errors.New("X did not reconnect. Use the same X account, paste the address right away, and try again")

// ReconnectX replaces a lost X grant on an owner database. X returns the
// browser to the registered loopback address, where nothing needs to answer.
// The owner pastes that address here. History and decisions stay as they are.
func (h *OwnerHost) ReconnectX(in io.Reader, out io.Writer) error {
	s := h.server
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.db.Begin()
	if e != nil {
		return internal
	}
	defer tx.Rollback()
	var id string
	var record xRecord
	if s.x.read(tx, "client", &id) != nil || s.x.read(tx, "admin", &record) != nil || record.Owner == "" {
		return invalidBackup
	}
	// The known owner is pinned here, so another account cannot take over.
	client := s.x.client(tx, "admin", id, &record)
	client.Save = nil
	tx.Rollback() // never hold the database while waiting for the owner
	fmt.Fprintf(out, "1. Open this link in any browser and approve the same X account:\n\n%s\n\n2. The next page won't load. Copy its full address, paste it here right away and press Enter:\n", client.Begin())
	line, e := bufio.NewReader(io.LimitReader(in, 4096)).ReadString('\n')
	if e != nil && e != io.EOF {
		return e
	}
	state, code, e := callbackCode(strings.TrimSpace(line))
	if e != nil {
		return e
	}
	tx, e = s.db.Begin()
	if e != nil {
		return internal
	}
	defer tx.Rollback()
	// Match the limit of the hosted review page, not the smaller CLI default.
	e = s.saveGrant(tx, "admin", client, state, code, 1000)
	switch {
	case e == nil:
		fmt.Fprintln(out, "X reconnected. History and decisions are unchanged.")
	case errors.Is(e, contracts.ErrAuth), errors.Is(e, contracts.ErrDenied), errors.Is(e, contracts.ErrProvider):
		return reconnectFailed
	}
	return e
}

func callbackCode(address string) (string, string, error) {
	if !strings.Contains(address, "://") {
		address = "http://" + address // some browsers hide the scheme
	}
	u, e := url.Parse(address)
	if e != nil || u.Scheme+"://"+u.Host+u.Path != contracts.CallbackURL {
		return "", "", errors.New("paste the full address that starts with " + contracts.CallbackURL)
	}
	q := u.Query()
	if q.Get("state") == "" || q.Get("code") == "" {
		return "", "", errors.New("X sign-in was canceled")
	}
	return q.Get("state"), q.Get("code"), nil
}
