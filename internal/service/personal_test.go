package service

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	. "github.com/sweeneyngo/fizz/internal/domain"
)

func TestPersonalDestination(t *testing.T) {
	db := filepath.Join(t.TempDir(), "private.db")
	data := picture(100)
	sum := sha1.Sum(data)
	created, placed, requests := 0, false, 0
	transport := xTransport(func(r *http.Request) (int, string) {
		requests++
		if r.URL.Host != "test.invalid" {
			t.Fatal("origin changed")
		}
		if r.URL.Path != "/api/server/version" && r.Header.Get("x-api-key") != "mock-private-key" {
			t.Fatal("missing key")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/server/version":
			return 200, `{"major":4}`
		case "GET /api/users/me":
			return 200, `{"id":"owner"}`
		case "GET /api/api-keys/me":
			return 200, `{"permissions":["user.read","album.read","album.create","albumAsset.create","asset.read","asset.upload"]}`
		case "POST /api/albums":
			created++
			fallthrough
		case "GET /api/albums/target":
			return 200, `{"id":"target","albumName":"Fizz Test","shared":false,"hasSharedLink":false,"albumUsers":[{"role":"owner","user":{"id":"owner"}}]}`
		case "POST /api/assets":
			return 201, `{"id":"asset","status":"created"}`
		case "GET /api/assets/asset":
			return 200, `{"id":"asset","ownerId":"owner","type":"IMAGE","isOffline":false,"isTrashed":false,"checksum":"` + base64.StdEncoding.EncodeToString(sum[:]) + `"}`
		case "PUT /api/albums/target/assets":
			placed = true
			return 200, `[{"id":"asset","success":true}]`
		case "GET /api/albums":
			if placed {
				return 200, `[{"id":"target"}]`
			}
			return 200, "[]"
		}
		t.Fatal("unexpected provider request")
		return 500, ""
	})
	boot := func() *Server {
		s, e := Open(db, false)
		if e != nil {
			t.Fatal(e)
		}
		if s.EnablePersonal(make([]byte, 32)) != nil {
			t.Fatal("init")
		}
		s.personalTransport = transport
		return s
	}
	s := boot()
	defer func() { s.Close() }()
	for _, name := range []string{"admin", "member"} {
		if s.Invite(name, new(bytes.Buffer)) != nil {
			t.Fatal("invite")
		}
	}
	run := func(actor string, c Command, ok bool) Response {
		tx, e := s.db.Begin()
		if e != nil {
			t.Fatal(e)
		}
		out, e := s.execute(tx, actor, c)
		if tx.Commit() != nil || (e == nil) != ok {
			t.Fatalf("unexpected result %s %s %v", c.Op, c.Value, e)
		}
		b, _ := json.Marshal(out)
		var stored []byte
		if s.db.QueryRow("SELECT data FROM users WHERE name=?", actor).Scan(&stored) != nil || bytes.Contains(stored, []byte("mock-private-key")) || bytes.Contains(b, []byte("mock-private-key")) {
			t.Fatal("cleartext")
		}
		return out
	}
	connect := Command{Op: "personal", Value: "connect", Source: "https://test.invalid", PersonalKey: "mock-private-key"}
	run("admin", connect, false)
	connect.Confirm = true
	run("member", connect, false)
	if requests != 0 {
		t.Fatal("unauthorized contact")
	}
	run("admin", connect, true)
	run("admin", connect, false)
	s.Close()
	s = boot()
	run("admin", Command{Op: "personal", Value: "status"}, true)
	staged := run("admin", Command{Op: "import", Media: data}, true).Items[0]
	send := Command{Op: "personal", Value: "upload", ID: staged.ID, Confirm: true}
	run("admin", send, false)
	run("admin", Command{Op: "label", ID: staged.ID, Value: "SFW"}, true)
	run("admin", send, true)
	run("admin", send, false)
	if !placed || created != 1 {
		t.Fatal("album state")
	}
	run("admin", Command{Op: "personal", Value: "disconnect", Confirm: true}, true)
	run("admin", Command{Op: "personal", Value: "status"}, false)
}
