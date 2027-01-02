package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

type xTransport func(*http.Request) (int, string)

func (f xTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	code, b := f(r)
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(b))}, nil
}

func TestPrivateX(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fizz.db")
	key := make([]byte, 32)
	var s *Server
	var transport xTransport
	boot := func() {
		var e error
		s, e = Open(path, false)
		if e != nil {
			t.Fatal(e)
		}
		if s.EnableX(key) != nil {
			t.Fatal("vault")
		}
		s.x.transport = transport
	}
	var challenge string
	requests, fail := 0, 0
	transport = func(r *http.Request) (int, string) {
		requests++
		if r.URL.Host != "api.x.com" || r.URL.Scheme != "https" {
			t.Fatal("origin")
		}
		if r.URL.Path == "/2/oauth2/token" {
			if fail == 429 {
				return 429, "limited"
			}
			v := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if r.Method != "POST" || r.FormValue("redirect_uri") != contracts.CallbackURL || base64.RawURLEncoding.EncodeToString(v[:]) != challenge || r.FormValue("client_secret") != "" {
				t.Fatal("PKCE")
			}
			return 200, `{"access_token":"private-access","refresh_token":"private-refresh","expires_in":7200,"scope":"like.read offline.access users.read bookmark.read tweet.read"}`
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private-access" {
			t.Fatal("unexpected provider operation")
		}
		switch r.URL.Path {
		case "/2/users/me":
			return 200, `{"data":{"id":"42"}}`
		case "/2/users/42/liked_tweets":
			if r.URL.Query().Get("max_results") != "10" {
				t.Fatal("unexpected budget")
			}
			if fail != 0 {
				return 200, `{"data":[{"id":"901"}],"meta":{}}`
			}
			if r.URL.Query().Get("pagination_token") == "more" {
				return 200, `{"data":[{"id":"201"},{"id":"202"}],"meta":{}}`
			}
			return 200, `{"data":[{"id":"201","text":"never retain"}],"meta":{"next_token":"more"}}`
		case "/2/users/42/bookmarks":
			if fail != 0 {
				return fail, "private-access"
			}
			return 200, `{"data":[{"id":"201"},{"id":"203"}],"meta":{}}`
		}
		t.Fatal("unexpected API route")
		return 500, ""
	}
	boot()
	defer func() { s.Close() }()
	call := func(route, method, body, token string, cookie *http.Cookie, code int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+route, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("expected %d got %d", code, w.Code)
		}
		if strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), "never retain") {
			t.Fatal("response leak")
		}
		return w
	}
	login := func(name string) string {
		var b bytes.Buffer
		if e := s.Invite(name, &b); e != nil {
			t.Fatal(e)
		}
		return call("/login", "POST", "", strings.TrimSpace(b.String()), nil, 200).Body.String()
	}
	admin, member := login("admin"), login("member")
	cmd := func(tok, op string, code int) Response {
		c := Command{Op: "x", Value: op}
		switch op {
		case "approved":
			c.Value = "connect"
			c.Confirm = true
		case "more":
			c.Source = "likes"
		case "other":
			c.User = "admin"
			c.Value = "list"
		}
		b, _ := json.Marshal(c)
		w := call("/command", "POST", string(b), tok, nil, code)
		var out Response
		if code == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("bad command response")
		}
		return out
	}
	call("/x/setup", "GET", "", "", nil, 400)
	cmd(member, "setup", 400)
	cmd(admin, "setup", 200)
	if call("/x/setup", "GET", "", "", nil, 200).Header().Get("Referrer-Policy") != "same-origin" {
		t.Fatal("setup POST needs same-origin provenance")
	}
	call("/x/setup", "POST", "client=public-client-identifier", "", nil, 200)
	call("/x/setup", "POST", "client=public-client-identifier", "", nil, 400)
	cmd(admin, "connect", 400)
	cmd(admin, "sync", 400)
	if requests != 0 {
		t.Fatal("network before confirmation")
	}
	start := strings.TrimPrefix(cmd(admin, "approved", 200).Launch, origin)
	w := call(start, "GET", "", "", nil, 303)
	loginURL, _ := url.Parse(w.Header().Get("Location"))
	q := loginURL.Query()
	challenge = q.Get("code_challenge")
	if loginURL.Host != "x.com" || q.Get("scope") != "tweet.read users.read offline.access like.read bookmark.read" {
		t.Fatal("wrong authorization")
	}
	cookie := w.Result().Cookies()[0]
	cb := "/callback?code=fake&state=" + q.Get("state")
	call(cb, "GET", "", "", nil, 400)
	call("/callback?code=fake&state=invalid", "GET", "", "", cookie, 400)
	call(cb, "GET", "", "", cookie, 303)
	call(cb, "GET", "", "", cookie, 400)
	if requests != 2 {
		t.Fatal("unexpected callback reads")
	}
	if x := cmd(admin, "status", 200).Live; !x.Connected || x.ReservedCents != 1 {
		t.Fatal("grant")
	}
	s.Close()
	boot()
	if x := cmd(admin, "sync", 200).Live; x.ReservedCents != 13 || x.Likes != 1 || x.Bookmarks != 2 || !x.MoreLikes {
		t.Fatal("sync")
	}
	cmd(admin, "more", 200)
	if len(cmd(admin, "list", 200).Items) != 3 {
		t.Fatal("dedup")
	}
	if len(cmd(member, "list", 200).Items) != 0 {
		t.Fatal("cross-owner leak")
	}
	cmd(member, "other", 400)
	cmd(admin, "more", 400)
	cmd(admin, "sync", 200)
	if x := cmd(admin, "list", 200); len(x.Items) != 2 || x.Live.Likes != 1 {
		t.Fatal("stale window")
	}
	cmd(admin, "more", 200)
	fail = 402
	cmd(admin, "sync", 400)
	if len(cmd(admin, "list", 200).Items) != 3 {
		t.Fatal("partial overwrite")
	}
	var b []byte
	if e := s.db.QueryRow("SELECT sealed FROM x_private WHERE name='admin'").Scan(&b); e != nil || bytes.Contains(b, []byte("private-access")) {
		t.Fatal("unencrypted token")
	}
	fail = 429
	cmd(admin, "sync", 400)
	before := requests
	cmd(admin, "sync", 400)
	if requests != before {
		t.Fatal("rate limit ignored")
	}
	cmd(admin, "disconnect", 200)
	start = strings.TrimPrefix(cmd(member, "approved", 200).Launch, origin)
	w = call(start, "GET", "", "", nil, 303)
	loginURL, _ = url.Parse(w.Header().Get("Location"))
	q = loginURL.Query()
	challenge = q.Get("code_challenge")
	cookie = w.Result().Cookies()[0]
	call("/callback?code=fake&state="+q.Get("state"), "GET", "", "", cookie, 429)
	s.Close()
	boot()
	cmd(member, "approved", 400)
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var record xRecord
	if s.x.read(tx, "admin", &record) != nil || record.Budget.ReservedCents == 0 {
		t.Fatal("disconnect reset meter")
	}
	record.RetryAt = time.Time{}
	record.Budget.ReservedCents = maxCents
	if s.x.write(tx, "admin", &record) != nil || tx.Commit() != nil {
		t.Fatal("set test limit")
	}
	cmd(admin, "approved", 400)
	if cmd(admin, "status", 200).Live.Connected || len(cmd(admin, "list", 200).Items) > 0 {
		t.Fatal("disconnect")
	}
}

// A long saved window, expired credentials and a lost page response must
// survive reopening the database without skipping, replacing or duplicating IDs.
func TestLongXWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.db")
	calls := 0
	outage := true
	transport := xTransport(func(r *http.Request) (int, string) {
		calls++
		switch r.URL.Path {
		case "/2/oauth2/token":
			if r.FormValue("grant_type") != "refresh_token" {
				t.Fatal("expected refresh")
			}
			return 200, `{"access_token":"rotated","refresh_token":"new","expires_in":7200,"scope":"like.read offline.access users.read bookmark.read tweet.read"}`
		case "/2/users/me":
			return 200, `{"data":{"id":"42"}}`
		case "/2/users/42/liked_tweets":
			if r.URL.Query().Get("pagination_token") != "cursor" || r.Header.Get("Authorization") != "Bearer rotated" {
				t.Fatal("lost cursor or grant")
			}
			if outage {
				return 503, ""
			}
			return 200, `{"data":[{"id":"10000"},{"id":"10001"}],"meta":{}}`
		}
		t.Fatal("unexpected route")
		return 500, ""
	})
	for pass := 0; pass < 2; pass++ {
		s, e := Open(path, false)
		if e != nil {
			t.Fatal(e)
		}
		if s.EnableX(make([]byte, 32)) != nil {
			t.Fatal("vault")
		}
		s.x.transport = transport
		if pass == 0 {
			if s.Invite("admin", new(bytes.Buffer)) != nil {
				t.Fatal("invite")
			}
			tx, _ := s.db.Begin()
			ids := make([]string, 10000)
			for n := range ids {
				ids[n] = strconv.Itoa(n + 1)
			}
			r := xRecord{Owner: "42", Token: contracts.Tokens{Access: "old", Refresh: "initial"}, IDs: map[string][]string{"likes": ids}, Next: map[string]string{"likes": "cursor"}}
			if s.x.write(tx, "admin", r) != nil || s.x.write(tx, "client", "test-client") != nil || tx.Commit() != nil {
				t.Fatal("seed")
			}
		}
		tx, e := s.db.Begin()
		if e != nil {
			t.Fatal(e)
		}
		_, e = s.x.command(tx, "admin", Command{Op: "x", User: "admin", Value: "more", Source: "likes"})
		if (e != nil) != outage || tx.Commit() != nil {
			t.Fatal(e)
		}
		tx, _ = s.db.Begin()
		out, e := s.x.command(tx, "admin", Command{Op: "x", User: "admin", Value: "list"})
		if e != nil || len(out.Items) != 10000+pass || out.Live.MoreLikes != outage || calls != 3+pass {
			t.Fatal("window or refresh mismatch", e, len(out.Items), calls)
		}
		tx.Rollback()
		s.Close()
		outage = false
	}
}

// X replaces the refresh token on every renewal. An unrelated failure right
// after it must not leave the database with the token X no longer accepts.
func TestRenewedGrantSurvivesIdentityFailure(t *testing.T) {
	for _, status := range []int{402, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			s, e := Open(filepath.Join(t.TempDir(), "renew.db"), false)
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			if s.EnableX(make([]byte, 32)) != nil || s.Invite("admin", new(bytes.Buffer)) != nil {
				t.Fatal("setup")
			}
			renewals, failing := 0, true
			s.x.transport = xTransport(func(r *http.Request) (int, string) {
				switch r.URL.Path {
				case "/2/oauth2/token":
					renewals++
					return 200, `{"access_token":"renewed","refresh_token":"new","expires_in":7200,"scope":"like.read offline.access users.read bookmark.read tweet.read"}`
				case "/2/users/me":
					if failing {
						return status, ""
					}
				case "/2/users/42/liked_tweets":
					if r.Header.Get("Authorization") != "Bearer renewed" {
						t.Error("used the replaced grant")
					}
					return 200, `{"data":[{"id":"1"}],"meta":{}}`
				}
				t.Error("unexpected request", r.URL.Path)
				return 500, ""
			})
			tx, _ := s.db.Begin()
			r := xRecord{Owner: "42", Token: contracts.Tokens{Access: "old", Refresh: "initial"}}
			if s.x.write(tx, "admin", r) != nil || s.x.write(tx, "client", "test-client") != nil || tx.Commit() != nil {
				t.Fatal("seed")
			}
			attempt := func() error {
				tx, _ := s.db.Begin()
				_, e := s.x.command(tx, "admin", Command{Op: "x", User: "admin", Value: "sync", Source: "likes"})
				if tx.Commit() != nil {
					t.Fatal("commit")
				}
				return e
			}
			if attempt() == nil {
				t.Fatal("expected a failed identity check")
			}
			tx, _ = s.db.Begin()
			e = s.x.read(tx, "admin", &r)
			tx.Rollback()
			if e != nil || r.Owner != "42" || r.Token.Access != "renewed" || r.Token.Refresh != "new" {
				t.Fatal("lost the renewed grant", e)
			}
			failing = false
			if e := attempt(); e != nil || renewals != 1 {
				t.Fatal("connection did not recover", e, renewals)
			}
		})
	}
}
