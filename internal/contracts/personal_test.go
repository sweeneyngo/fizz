package contracts

import (
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"github.com/sweeneyngo/fizz/internal/providers"
	"net/http"
	"strings"
	"testing"
)

func TestPersonal(t *testing.T) {
	data := providers.Fixture("landscape")
	sum := sha1.Sum(data)
	var shared, linked, member, extra, wrongOwner, fail bool
	writes, uploads := 0, 0
	status := "duplicate"
	c := &Client{Transport: fake(func(r *http.Request) (int, string) {
		if r.URL.Host != "example.invalid" || r.URL.Scheme != "https" {
			t.Fatal("wrong origin")
		}
		if r.URL.Path == "/api/server/version" {
			if r.Header.Get("x-api-key") != "" {
				t.Fatal("early key")
			}
			return 200, `{"major":4}`
		}
		if r.Header.Get("x-api-key") != "test" {
			t.Fatal("wrong key")
		}
		if r.Method != "GET" {
			writes++
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/users/me":
			if wrongOwner {
				return 200, `{"id":"other"}`
			}
			return 200, `{"id":"me"}`
		case "GET /api/api-keys/me":
			suffix := ""
			if extra {
				suffix = `,"all"`
			}
			return 200, `{"permissions":["user.read","album.read","album.create","asset.upload","albumAsset.create","asset.read"` + suffix + `]}`
		case "POST /api/albums", "GET /api/albums/pinned":
			return 200, fmt.Sprintf(`{"id":"pinned","albumName":"Fizz Test","shared":%t,"hasSharedLink":%t,"albumUsers":[{"role":"owner","user":{"id":"me"}}]}`, shared, linked)
		case "POST /api/assets":
			uploads++
			return 201, `{"id":"new","status":"` + status + `"}`
		case "GET /api/assets/new":
			return 200, `{"id":"new","ownerId":"me","type":"IMAGE","isTrashed":false,"isOffline":false,"checksum":"` + base64.StdEncoding.EncodeToString(sum[:]) + `"}`
		case "GET /api/albums":
			if r.URL.Query().Get("assetId") != "new" {
				t.Fatal("unfiltered")
			}
			if member {
				return 200, `[{"id":"pinned"}]`
			}
			return 200, "[]"
		case "PUT /api/albums/pinned/assets":
			if fail {
				return 503, ""
			}
			member = true
			return 200, `[{"id":"new","success":true}]`
		}
		t.Fatal("unexpected request", r.Method, r.URL.Path)
		return 500, ""
	})}
	p := Personal{Origin: "https://example.invalid", Key: "test"}
	extra = true
	if e := p.Create(c); e == nil || writes > 0 || !strings.Contains(e.Error(), "Select all") || !strings.Contains(e.Error(), "albumAsset.create") {
		t.Fatalf("expected actionable full-access error before any write, got %v", e)
	}
	extra = false
	if e := p.Create(c); e != nil {
		t.Fatal(e)
	}
	var asset string
	for _, v := range []*bool{&linked, &shared, &wrongOwner} {
		*v = true
		if p.Send(c, data, &asset) == nil || writes != 1 {
			t.Fatal("unsafe album")
		}
		*v = false
	}
	if p.Send(c, data, &asset) == nil || asset != "" || writes != 2 {
		t.Fatal("adopted unrelated duplicate")
	}
	status = "created"
	fail = true
	if p.Send(c, data, &asset) == nil || asset == "" {
		t.Fatal("missing checkpoint")
	}
	fail = false
	if e := p.Send(c, data, &asset); e != nil || uploads != 2 || !member {
		t.Fatal("retry", e)
	}
	status = "duplicate"
	asset = ""
	before := writes
	if e := p.Send(c, data, &asset); e != nil || writes != before+1 || asset != "new" {
		t.Fatal("already placed", e)
	}
}

func TestDuplicateLosesMembership(t *testing.T) {
	data := providers.Fixture("landscape")
	sum := sha1.Sum(data)
	member := true
	c := &Client{Transport: fake(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/api/server/version":
			return 200, `{"major":4}`
		case "/api/users/me":
			return 200, `{"id":"me"}`
		case "/api/albums/pinned":
			return 200, `{"id":"pinned","albumName":"Fizz Test","shared":false,"hasSharedLink":false,"albumUsers":[{"role":"owner","user":{"id":"me"}}]}`
		case "/api/assets":
			return 200, `{"id":"existing","status":"duplicate"}`
		case "/api/albums":
			if member {
				member = false
				return 200, `[{"id":"pinned"}]`
			}
			return 200, "[]"
		case "/api/assets/existing":
			return 200, `{"id":"existing","ownerId":"me","type":"IMAGE","isTrashed":false,"isOffline":false,"checksum":"` + base64.StdEncoding.EncodeToString(sum[:]) + `"}`
		}
		t.Error("unexpected placement")
		return 500, ""
	})}
	p := Personal{Origin: "https://example.invalid", Key: "test", Owner: "me", Album: "pinned"}
	var asset string
	for range 2 {
		if p.Send(c, data, &asset) == nil || asset != "" {
			t.Fatal("duplicate became retryable")
		}
	}
}
