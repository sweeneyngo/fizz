package service

import (
	"bytes"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

// The owner reads the link, signs in and pastes the address X returned.
type pastedAddress func() string

func (f pastedAddress) Read(b []byte) (int, error) { return copy(b, f()), nil }

func TestReconnectX(t *testing.T) {
	path, key := testOwnerDB(t, t.TempDir())
	h, e := OpenOwner(path, key, "https://example.invalid/fizz/")
	if e != nil {
		t.Fatal(e)
	}
	defer h.Close()
	record := func(change func(*xRecord)) xRecord {
		t.Helper()
		tx, _ := h.server.db.Begin()
		defer tx.Rollback()
		var r xRecord
		if h.server.x.read(tx, "admin", &r) != nil {
			t.Fatal("read")
		}
		if change != nil {
			change(&r)
			if h.server.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
				t.Fatal("write")
			}
		}
		return r
	}
	// The review page allows more each month than the CLI default of 100 cents.
	record(func(r *xRecord) { r.Budget.reserve("Refresh", 904, time.Now()) })
	account, requests := "999", 0
	h.server.x.transport = xTransport(func(r *http.Request) (int, string) {
		requests++
		if r.URL.Path == "/2/oauth2/token" {
			if r.FormValue("code") != "approved" || r.FormValue("code_verifier") == "" {
				t.Error("bad exchange")
			}
			return 200, `{"access_token":"new","refresh_token":"next","expires_in":7200,"scope":"bookmark.read like.read users.read tweet.read offline.access"}`
		}
		return 200, `{"data":{"id":"` + account + `"}}`
	})
	link := regexp.MustCompile(`https://x\.com/\S+`)
	connect := func(address string) error {
		var out bytes.Buffer
		return h.ReconnectX(pastedAddress(func() string {
			u, _ := url.Parse(link.FindString(out.String()))
			return address + "?state=" + u.Query().Get("state") + "&code=approved\n"
		}), &out)
	}
	if connect("https://example.invalid/callback") == nil || requests != 0 {
		t.Fatal("accepted another address")
	}
	if connect(contracts.CallbackURL) == nil || record(nil).Token.Access != "" || record(nil).Owner != "123" {
		t.Fatal("accepted another X account")
	}
	account = "123"
	if e := connect(contracts.CallbackURL); e != nil {
		t.Fatal(e)
	}
	r := record(nil)
	if r.Token.Access != "new" || r.Token.Refresh != "next" || r.Owner != "123" || r.Budget.ReservedCents != 906 {
		t.Fatal("did not reconnect", r.Owner, r.Budget.ReservedCents)
	}
	tx, _ := h.server.db.Begin()
	defer tx.Rollback()
	if a, e := snapshot(tx, h.server.x.vault); e != nil || len(a.History.Rows) != 1 {
		t.Fatal("history changed", e)
	}
}
