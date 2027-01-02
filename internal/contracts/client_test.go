package contracts

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

type fake func(*http.Request) (int, string)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"60"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func TestX(t *testing.T) {
	v, e := NewVault(make([]byte, 32))
	if e != nil {
		t.Fatal(e)
	}
	var sealed []byte
	x := X{Owner: "42", ClientID: "test", Save: func(tok Tokens) error { sealed = v.Seal("42", "x", tok); return nil }}
	status := 200
	refreshes := 0
	x.Transport = fake(func(r *http.Request) (int, string) {
		if r.URL.Host != "api.x.com" {
			t.Fatal("unexpected host")
		}
		if r.URL.Path == "/2/oauth2/token" {
			if r.FormValue("grant_type") == "refresh_token" {
				refreshes++
			} else if r.FormValue("code_verifier") == "" {
				t.Fatal("missing verifier")
			}
			return 200, `{"access_token":"fixture-token","refresh_token":"fixture-refresh","expires_in":3600,"scope":"bookmark.read like.read users.read tweet.read offline.access"}`
		}
		if r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Fatal("missing bearer")
		}
		if status != 200 {
			return status, "fixture-token"
		}
		switch r.URL.Path {
		case "/2/users/me":
			return 200, `{"data":{"id":"42"}}`
		case "/2/users/42/liked_tweets":
			if r.URL.Query().Get("pagination_token") == "two" {
				return 200, `{"data":[{"id":"10"}],"meta":{}}`
			}
			return 200, `{"data":[{"id":"9"}],"meta":{"next_token":"two"}}`
		case "/2/users/42/bookmarks":
			return 200, `{"data":[{"id":"9"}],"meta":{}}`
		}
		return 404, ""
	})
	login, _ := url.Parse(x.Begin())
	if login.Host != "x.com" || login.Query().Get("redirect_uri") != CallbackURL || !validScopes(login.Query().Get("scope")) || login.Query().Get("code_challenge_method") != "S256" {
		t.Fatal("bad OAuth request")
	}
	state := login.Query().Get("state")
	if x.Callback("bad", "code") == nil || x.Callback(state, "code") != nil || x.Callback(state, "code") == nil {
		t.Fatal("state")
	}
	if bytes.Contains(sealed, []byte("fixture-token")) {
		t.Fatal("plaintext")
	}
	if _, e := v.Open("43", "x", sealed); e == nil {
		t.Fatal("cross-account read")
	}
	if _, e := v.Open("42", "x", sealed); e != nil {
		t.Fatal(e)
	}
	x.token.Expires = time.Now()
	a, next, e := x.Links("likes", "")
	if e != nil || next != "two" || refreshes != 1 {
		t.Fatal("page one", e)
	}
	b, _, e := x.Links("likes", next)
	if e != nil || b[0] != "10" {
		t.Fatal("page two")
	}
	c, _, e := x.Links("bookmarks", "")
	if e != nil || a[0] != c[0] {
		t.Fatal("overlap")
	}
	status = 429
	if _, _, e = x.Links("likes", ""); e != ErrRate || time.Until(x.RetryAt) < 59*time.Second {
		t.Fatal("rate limit")
	}
	status = 401
	x.RetryAt = time.Time{}
	if _, _, e = x.Links("likes", ""); !errors.Is(e, ErrDenied) || refreshes != 2 || x.token.Refresh != "fixture-refresh" {
		t.Fatal("one refusal lost the grant", e)
	}
}

// X can refuse one read, end an access token early or end the whole grant.
// Only the last one disconnects the account.
func TestRefusedRead(t *testing.T) {
	const renewed = `{"access_token":"new","refresh_token":"next","expires_in":7200,"scope":"bookmark.read like.read users.read tweet.read offline.access"}`
	for _, tc := range []struct {
		name         string
		read, token  int
		reply, keeps string
		want         error
		calls        int
	}{
		{"access ended early", 401, 200, renewed, "next", nil, 4},
		{"forbidden", 403, 0, "", "first", ErrDenied, 1},
		{"renewal unavailable", 401, 503, "", "first", ErrProvider, 2},
		{"renewal refused", 401, 403, "", "first", ErrDenied, 2},
		{"grant ended", 401, 400, `{"error":"invalid_grant"}`, "", ErrAuth, 2},
		{"refresh token used", 401, 400, `{"error":"invalid_request","error_description":"Value passed for the token was invalid."}`, "", ErrAuth, 2},
		{"bad request", 401, 400, `{"error":"invalid_request","error_description":"Missing required parameter."}`, "first", ErrProvider, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			x := X{Owner: "42", ClientID: "test", Save: func(Tokens) error { return nil }}
			x.Restore(Tokens{Access: "old", Refresh: "first", Expires: time.Now().Add(time.Hour)})
			x.Transport = fake(func(r *http.Request) (int, string) {
				calls++
				switch {
				case r.URL.Path == "/2/oauth2/token":
					return tc.token, tc.reply
				case r.Header.Get("Authorization") == "Bearer old":
					return tc.read, ""
				case r.URL.Path == "/2/users/me":
					return 200, `{"data":{"id":"42"}}`
				}
				return 200, `{"data":[{"id":"9"}],"meta":{}}`
			})
			ids, _, e := x.Links("likes", "")
			if !errors.Is(e, tc.want) || (e == nil) != (len(ids) == 1) || x.token.Refresh != tc.keeps || calls != tc.calls {
				t.Fatal(e, ids, x.token.Refresh, calls)
			}
		})
	}
}
func TestImmich(t *testing.T) {
	data := providers.Fixture("green")
	hash := sha1.Sum(data)
	checksum := base64.StdEncoding.EncodeToString(hash[:])
	m := Immich{Owner: "A", AlbumID: "shared", Key: "fixture", TagIDs: map[domain.Label]string{domain.Safe: "safe"}}
	role, owner, version := "editor", "A", "4"
	uploaded, tagged, placed, partial := false, false, false, true
	m.Transport = fake(func(r *http.Request) (int, string) {
		if r.Header.Get("x-api-key") != "fixture" || r.URL.Host != "immich.invalid" {
			t.Fatal("auth")
		}
		switch r.URL.Path {
		case "/api/server/version":
			return 200, `{"major":` + version + `}`
		case "/api/users/me":
			return 200, `{"id":"A"}`
		case "/api/albums/shared":
			return 200, `{"id":"shared","shared":true,"albumName":"Artwork","albumUsers":[{"role":"` + role + `","user":{"id":"A"}}]}`
		case "/api/assets":
			f, _, e := r.FormFile("assetData")
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if !bytes.Equal(b, data) {
				t.Fatal("upload corrupted")
			}
			if uploaded {
				return 200, `{"id":"a","status":"duplicate"}`
			}
			uploaded = true
			return 201, `{"id":"a","status":"created"}`
		case "/api/assets/a":
			tags := "[]"
			if tagged {
				tags = `[{"id":"safe","value":"SFW"}]`
			}
			return 200, `{"id":"a","type":"IMAGE","ownerId":"` + owner + `","isOffline":false,"isTrashed":false,"checksum":"` + checksum + `","tags":` + tags + `}`
		case "/api/albums":
			if r.URL.Query().Get("assetId") != "a" {
				t.Fatal("missing asset filter")
			}
			if placed {
				return 200, `[{"id":"shared"}]`
			}
			return 200, "[]"
		case "/api/tags/safe/assets":
			tagged = true
			return 200, `[{"id":"a","success":true}]`
		case "/api/albums/shared/assets":
			if partial {
				return 200, `[{"id":"a","success":false}]`
			}
			placed = true
			return 200, `[{"id":"a","success":true}]`
		}
		return 404, ""
	})
	for range 2 {
		if a, e := m.Upload("A", data); a != "a" || e != nil {
			t.Fatal("upload", e)
		}
	}
	owner = "B"
	if _, ok := m.Get("a"); ok {
		t.Fatal("wrong owner")
	}
	owner = "A"
	if m.Place("a", "Artwork") == nil || m.Tag("a", domain.Safe) != nil || m.Place("a", "Artwork") == nil {
		t.Fatal("partial success")
	}
	partial = false
	if e := m.Place("a", "Artwork"); e != nil {
		t.Fatal(e)
	}
	if a, ok := m.Get("a"); !ok || a.Album != "Artwork" || a.Tag != domain.Safe {
		t.Fatal("verification")
	}
	role = "viewer"
	if m.Check() == nil {
		t.Fatal("viewer allowed")
	}
	role = "editor"
	version = "3"
	if m.Check() == nil {
		t.Fatal("unsupported version")
	}
}

func TestMP4Type(t *testing.T) {
	b := append([]byte{0, 0, 0, 24}, []byte("ftypisom0000")...)
	m := Immich{Owner: "A", AlbumID: "shared", Key: "test"}
	h := sha1.Sum(b)
	sum := base64.StdEncoding.EncodeToString(h[:])
	m.Transport = fake(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/api/server/version":
			return 200, `{"major":4}`
		case "/api/users/me":
			return 200, `{"id":"A"}`
		case "/api/albums/shared":
			return 200, `{"id":"shared","shared":true,"albumName":"Artwork","albumUsers":[{"role":"editor","user":{"id":"A"}}]}`
		case "/api/assets":
			f, header, e := r.FormFile("assetData")
			if e != nil {
				t.Fatal(e)
			}
			f.Close()
			if header.Filename != "fixture.mp4" {
				t.Errorf("video uploaded as %s", header.Filename)
			}
			return 201, `{"id":"a","status":"created"}`
		case "/api/assets/a":
			return 200, `{"id":"a","ownerId":"A","type":"IMAGE","isOffline":false,"isTrashed":false,"checksum":"` + sum + `"}`
		case "/api/albums":
			return 200, "[]"
		}
		return 404, ""
	})
	if _, e := m.Upload("A", b); e != nil {
		t.Fatal(e)
	}
	if _, ok := m.Get("a"); ok {
		t.Fatal("video accepted as image")
	}
}

func TestReadOnlyScopeEnforcement(t *testing.T) {
	for _, scope := range []string{"", readScopes + " like.write", "tweet.read users.read offline.access like.read like.read", "tweet.read users.read offline.access bookmark.write like.read"} {
		if validScopes(scope) {
			t.Fatal("accepted missing or expanded grant")
		}
	}
}

func TestProbe(t *testing.T) {
	n := 0
	rt := fake(func(r *http.Request) (int, string) {
		n++
		if r.Method != "GET" || r.URL.Host != "example.invalid" {
			t.Fatal("unexpected request")
		}
		if r.URL.Path == "/api/server/version" && r.Header.Get("x-api-key") == "" {
			return 200, `{"major":4}`
		}
		if r.URL.Path == "/api/users/me" && r.Header.Get("x-api-key") == "test" {
			return 200, `{"id":"me"}`
		}
		t.Fatal("unexpected path or auth")
		return 500, ""
	})
	for _, bad := range []string{"http://example.invalid", "https://other@example.invalid", "https://example.invalid/path"} {
		if _, e := Probe(rt, bad, "test"); e == nil {
			t.Fatal("unsafe URL")
		}
	}
	if v, e := Probe(rt, "https://example.invalid", "test"); e != nil || v != "4.0.0" || n != 2 {
		t.Fatal(v, e)
	}
	if _, e := Probe(fake(func(r *http.Request) (int, string) {
		if r.Header.Get("x-api-key") != "" {
			t.Fatal("leak")
		}
		return 502, ""
	}), "https://example.invalid", "test"); e == nil {
		t.Fatal("accepted gateway error")
	}
}
