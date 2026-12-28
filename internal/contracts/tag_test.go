package contracts

import (
	"github.com/sweeneyngo/fizz/internal/domain"
	"net/http"
	"testing"
)

func TestPersonalTag(t *testing.T) {
	p := Personal{Origin: "https://example.invalid", Owner: "owner", Key: "test", Album: "album"}
	label := ""
	var malformed string
	member := false
	writes := 0
	c := Client{Transport: fake(func(r *http.Request) (int, string) {
		if r.Method != "GET" {
			writes++
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/server/version":
			return 200, `{"major":4}`
		case "GET /api/users/me":
			return 200, `{"id":"owner"}`
		case "GET /api/albums/album":
			return 200, `{"id":"album","albumName":"Fizz Test","shared":false,"hasSharedLink":false,"albumUsers":[{"role":"owner","user":{"id":"owner"}}]}`
		case "GET /api/albums":
			if member {
				return 200, `[{"id":"album"}]`
			}
			return 200, "[]"
		case "GET /api/assets/item":
			if malformed != "" {
				return 200, `{"id":"item","ownerId":"owner","checksum":"sum","isOffline":false,"isTrashed":false` + malformed
			}
			return 200, `{"id":"item","ownerId":"owner","checksum":"sum","isOffline":false,"isTrashed":false,"tags":[{"id":"test","value":"` + label + `"}]}`
		case "GET /api/tags":
			return 200, "[]"
		case "PUT /api/tags":
			return 200, `[{"id":"test","value":"SFW"}]`
		case "PUT /api/tags/test/assets":
			label = "SFW"
			return 200, `[{"id":"item","success":true}]`
		}
		t.Fatal("unexpected tag request")
		return 500, ""
	})}
	if p.Tag(&c, "item", "sum", domain.Safe) == nil {
		t.Fatal("nonmember")
	}
	member = true
	for _, malformed = range []string{"}", `,"tags":null}`} {
		if p.Tag(&c, "item", "sum", domain.Safe) == nil || writes != 0 {
			t.Fatal("wrote with missing labels")
		}
	}
	malformed = ""
	if p.Tag(&c, "item", "wrong", domain.Safe) == nil || p.Tag(&c, "item", "sum", domain.Review) == nil {
		t.Fatal("unchecked decision")
	}
	label = "NSFW"
	if p.Tag(&c, "item", "sum", domain.Safe) == nil || writes != 0 {
		t.Fatal("conflicting tag")
	}
	label = ""
	for range 2 {
		if e := p.Tag(&c, "item", "sum", domain.Safe); e != nil {
			t.Fatal(e)
		}
	}
	if writes != 2 {
		t.Fatalf("expected create and tag once, got %d writes", writes)
	}
}
