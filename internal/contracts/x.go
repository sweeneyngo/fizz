package contracts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const xBase = "https://api.x.com/2"
const CallbackURL = "http://127.0.0.1:18787/callback"
const readScopes = "tweet.read users.read offline.access like.read bookmark.read"

var numeric = regexp.MustCompile("^[0-9]{1,20}$")

func validScopes(scope string) bool {
	allowed := strings.Fields(readScopes)
	got := strings.Fields(scope)
	if len(got) != len(allowed) {
		return false
	}
	for _, v := range allowed {
		if !slices.Contains(got, v) {
			return false
		}
	}
	return true
}

type Tokens struct {
	Access, Refresh string
	Expires         time.Time
}

// XResource identifies returned resources, independent of local reservations.
type XResource string

const (
	XOwned     XResource = "Owned reads"
	XPostRead  XResource = "Posts"
	XUserRead  XResource = "Users"
	XMediaRead XResource = "Media"
)

type X struct {
	Observe func(XResource, string)
	Client
	ClientID, Owner string
	Save            func(Tokens) error
	token           Tokens
	state, verifier string
}

func (x *X) observed(kind XResource, id string) {
	if x.Observe != nil && id != "" {
		x.Observe(kind, id)
	}
}

func (x *X) Restore(t Tokens) { x.token = t }
func (x *X) Begin() string {
	x.state = rand.Text()
	x.verifier = rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(x.verifier))
	return "https://x.com/i/oauth2/authorize?" + url.Values{
		"client_id": {x.ClientID}, "scope": {readScopes}, "state": {x.state}, "response_type": {"code"}, "redirect_uri": {CallbackURL}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}.Encode()
}
func (x *X) Matches(state string) bool { return state != "" && state == x.state }
func (x *X) Callback(state, code string) error {
	if state == "" || state != x.state || code == "" {
		return ErrAuth
	}
	v := x.verifier
	x.state = ""
	x.verifier = ""
	return x.exchange(url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {CallbackURL}, "code_verifier": {v}, "code": {code}})
}
func (x *X) exchange(form url.Values) error {
	form.Set("client_id", x.ClientID)
	var r struct {
		Scope   string `json:"scope"`
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
	}
	if e := x.call("POST", xBase+"/oauth2/token", "application/x-www-form-urlencoded", "Accept", "application/json", []byte(form.Encode()), &r); e != nil {
		return e
	}
	if r.Access == "" || r.Refresh == "" || r.Expires < 60 || x.Save == nil || !validScopes(r.Scope) {
		return ErrAuth
	}
	t := Tokens{r.Access, r.Refresh, time.Now().Add(time.Duration(r.Expires) * time.Second)}
	// X replaces the old refresh token as soon as it issues this one. Keep the
	// new grant before the identity check, which can fail for lack of credits
	// or an outage. A renewal stays with the account that first signed in.
	if form.Get("grant_type") == "refresh_token" {
		if x.Save(t) != nil {
			return ErrAuth
		}
		x.token = t
	}
	var me struct{ Data struct{ ID string } }
	if e := x.call("GET", xBase+"/users/me", "", "Authorization", "Bearer "+t.Access, nil, &me); e != nil {
		return e
	}
	if !numeric.MatchString(me.Data.ID) || x.Owner != "" && me.Data.ID != x.Owner {
		return ErrAuth
	}
	x.observed(XUserRead, me.Data.ID)
	x.Owner = me.Data.ID
	if x.Save(t) != nil {
		return ErrAuth
	}
	x.token = t
	return nil
}
func (x *X) get(path string, out any) error {
	if !numeric.MatchString(x.Owner) || x.token.Access == "" {
		return ErrAuth
	}
	fresh := time.Until(x.token.Expires) < 30*time.Second
	if fresh {
		if e := x.renew(); e != nil {
			return e
		}
	}
	e := x.call("GET", xBase+path, "", "Authorization", "Bearer "+x.token.Access, nil, out)
	if e != errUnauthorized || fresh {
		return e
	}
	// X can end an access token early. Only a rejected refresh token ends the
	// grant, so renew once and repeat the read.
	if e = x.renew(); e != nil {
		return e
	}
	return x.call("GET", xBase+path, "", "Authorization", "Bearer "+x.token.Access, nil, out)
}
func (x *X) renew() error {
	e := ErrAuth
	if x.token.Refresh != "" {
		e = x.exchange(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {x.token.Refresh}})
	}
	if e == ErrAuth {
		x.token = Tokens{}
	}
	return e
}
func (x *X) Links(source, cursor string) ([]string, string, error) {
	return x.Page(source, cursor, 10)
}
func (x *X) Page(source, cursor string, size int) ([]string, string, error) {
	return x.page(source, cursor, size, nil)
}
func (x *X) MembershipPage(source, cursor string, hasMedia map[string]bool) ([]string, string, error) {
	return x.page(source, cursor, 10, hasMedia)
}
func (x *X) page(source, cursor string, size int, hasMedia map[string]bool) ([]string, string, error) {
	if size < 5 || size > 100 {
		return nil, "", ErrProvider
	}
	path := map[string]string{"likes": "/liked_tweets", "bookmarks": "/bookmarks"}[source]
	if source == "folders" {
		path = "/bookmarks/folders"
	}
	if folder, ok := strings.CutPrefix(source, "folder/"); ok && numeric.MatchString(folder) {
		path = "/bookmarks/folders/" + folder
	}
	if path == "" {
		return nil, "", ErrProvider
	}
	q := url.Values{"max_results": {strconv.Itoa(size)}}
	if cursor != "" {
		q.Set("pagination_token", cursor)
	}
	if hasMedia != nil {
		// Request attachment keys, not expanded users or media objects.
		q.Set("tweet.fields", "attachments,text")
	}
	return x.linkPage("/users/"+x.Owner+path+"?"+q.Encode(), size, hasMedia)
}

// Compare the grant with the pinned owner and ask for the provider default
// page without fields, expansion, a cursor or a max_results parameter.
func (x *X) CheckBookmarks() ([]string, string, error) {
	var me struct{ Data struct{ ID string } }
	if e := x.get("/users/me", &me); e != nil {
		return nil, "", e
	}
	if me.Data.ID != x.Owner {
		return nil, "", ErrAuth
	}
	x.observed(XUserRead, me.Data.ID)
	return x.linkPage("/users/"+x.Owner+"/bookmarks", 100, nil)
}
func (x *X) linkPage(endpoint string, size int, hasMedia map[string]bool) ([]string, string, error) {
	var r struct {
		Data []struct {
			ID          string
			Text        *string
			Attachments *struct {
				Keys []string `json:"media_keys"`
			}
		}
		Meta *struct {
			Next  string `json:"next_token"`
			Count *int   `json:"result_count"`
		}
		Errors []any
	}
	if e := x.get(endpoint, &r); e != nil {
		return nil, "", e
	}
	if r.Meta == nil || hasMedia != nil && r.Meta.Count == nil || r.Meta.Count != nil && *r.Meta.Count != len(r.Data) || len(r.Errors) > 0 || len(r.Data) > size || len(r.Meta.Next) > 2048 {
		return nil, "", ErrProvider
	}
	var ids []string
	for _, p := range r.Data {
		if !numeric.MatchString(p.ID) {
			return nil, "", ErrProvider
		}
		if hasMedia != nil {
			// Only positive keys can reopen a previous no-media decision.
			// An ID alone is inconclusive. Keep a positive hint across both feeds.
			if p.Attachments != nil && len(p.Attachments.Keys) > 0 {
				hasMedia[p.ID] = true
			} else if p.Text != nil && !hasMedia[p.ID] {
				hasMedia[p.ID] = false
			}
		}
		x.observed(XOwned, p.ID)
		ids = append(ids, p.ID)
	}
	return ids, r.Meta.Next, nil
}
