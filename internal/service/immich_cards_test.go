package service

import (
	"bytes"
	"encoding/json"
	"github.com/sweeneyngo/fizz/internal/contracts"
	"net/http"
	"testing"
)

func TestImmichCards(t *testing.T) {
	s, _ := previewFixture(t, nil)
	if s.EnablePersonal(make([]byte, 32)) != nil {
		t.Fatal("vault")
	}
	u := newAccount("admin")
	u.PersonalSeal = s.personalVault.Seal("admin", personalPurpose, personalRecord{LibraryOnly: true, Connection: contracts.Personal{Origin: "https://test.invalid", Key: "mock", Owner: "one"}})
	data, _ := json.Marshal(u)
	tx, _ := s.db.Begin()
	v := &xCopy{Direct: true, Verified: true, XOwner: "11", Post: "2", Key: "7_2", Author: "4", Owner: "one", Origin: "https://test.invalid", Asset: "asset", Checksum: "sum", Label: "SFW"}
	if _, e := tx.Exec("UPDATE users SET data=? WHERE name='admin'", data); e != nil || s.x.write(tx, "media:admin", copyLedger{"2/7_2": v}) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	saveFixturePost(t, s) // Another post by this author, seeded with a mock before blocking X.
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("X contacted"); return 500, "" })
	photo := picture(100)
	checksum := "wrong"
	calls := 0
	s.personalTransport = xTransport(func(r *http.Request) (int, string) {
		calls++
		if r.Method != "GET" || r.URL.Host != "test.invalid" {
			t.Fatal("unexpected provider")
		}
		switch r.URL.RequestURI() {
		case "/api/server/version":
			return 200, `{"major":4}`
		case "/api/users/me":
			return 200, `{"id":"one"}`
		case "/api/api-keys/me":
			return 200, `{"permissions":["user.read","asset.upload","asset.read","tag.read","tag.create","tag.asset","asset.view"]}`
		case "/api/assets/asset":
			return 200, `{"id":"asset","ownerId":"one","checksum":"` + checksum + `","isOffline":false,"isTrashed":false,"tags":[{"value":"SFW"}]}`
		case "/api/assets/asset/thumbnail?size=thumbnail":
			if checksum != "sum" {
				t.Fatal("unverified download")
			}
			return 200, string(photo)
		}
		t.Fatal("unexpected request")
		return 500, ""
	})
	host := OwnerHost{server: s}
	if n, e := host.BackfillImmich(); e != nil || n.Skipped != 1 {
		t.Fatal(n, e)
	}
	checksum = "sum"
	if n, e := host.BackfillImmich(); e != nil || n.Stored != 1 {
		t.Fatal(n, e)
	}
	before := calls
	if n, e := host.BackfillImmich(); e != nil || n.Existing != 1 || calls != before {
		t.Fatal(n, e, calls)
	}
	s = restartPreviewFixture(t, s)
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("network after restart"); return 500, "" })
	b := pairWithPosters(t, s, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	id := snap.History.Rows[0].ID
	if !snap.Recovered[id] || !snap.Missing[id] {
		t.Fatal("expected a display-only card")
	}
	w := b.send(uiRequest{Op: "thumbnail", ID: id}, 200, nil)
	if !bytes.Equal(w.Body.Bytes(), photo) || w.Header().Get("X-Fizz-Author") != "4" || w.Header().Get("X-Fizz-Handle") != "kaijo" || w.Header().Get("X-Fizz-Text") != "" {
		t.Fatal("missing legacy data")
	}
	b.send(uiRequest{Op: "prepare", Action: "preview", ID: id}, 400, nil)
}
