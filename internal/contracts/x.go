package contracts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"time"
)

const xBase = "https://x.invalid/2"

type Tokens struct {
	Access, Refresh string
	Expires         time.Time
}
type X struct {
	Client
	ClientID, Owner string
	Save            func(Tokens) error
	token           Tokens
	state, verifier string
	cleanup         bool
}

func (x *X) Begin(cleanup bool) string {
	x.state = rand.Text()
	x.verifier = rand.Text() + rand.Text()
	x.cleanup = false
	x.token = Tokens{}
	scopes := "tweet.read users.read offline.access like.read bookmark.read"
	if cleanup {
		scopes += " like.write bookmark.write"
		x.cleanup = true
	}
	sum := sha256.Sum256([]byte(x.verifier))
	return "https://x.invalid/i/oauth2/authorize?" + url.Values{
		"client_id": {x.ClientID}, "scope": {scopes}, "state": {x.state}, "response_type": {"code"}, "redirect_uri": {"https://fizz.invalid/callback"}, "code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}.Encode()
}
func (x *X) Callback(state, code string) error {
	if state == "" || state != x.state || code == "" {
		return ErrAuth
	}
	v := x.verifier
	x.state = ""
	x.verifier = ""
	return x.exchange(url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {"https://fizz.invalid/callback"}, "code_verifier": {v}, "code": {code}})
}
func (x *X) exchange(form url.Values) error {
	form.Set("client_id", x.ClientID)
	var r struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
	}
	if e := x.call("POST", xBase+"/oauth2/token", "application/x-www-form-urlencoded", "Accept", "application/json", []byte(form.Encode()), &r); e != nil {
		return e
	}
	if r.Access == "" || r.Refresh == "" || r.Expires < 60 || x.Save == nil || !id.MatchString(x.Owner) {
		return ErrAuth
	}
	t := Tokens{r.Access, r.Refresh, time.Now().Add(time.Duration(r.Expires) * time.Second)}
	var me struct{ Data struct{ ID string } }
	if e := x.call("GET", xBase+"/users/me", "", "Authorization", "Bearer "+t.Access, nil, &me); e != nil {
		return e
	}
	if me.Data.ID != x.Owner || x.Save(t) != nil {
		return ErrAuth
	}
	x.token = t
	return nil
}
func (x *X) request(method, path string, out any) error {
	if x.token.Access == "" {
		return ErrAuth
	}
	if time.Until(x.token.Expires) < 30*time.Second {
		if e := x.exchange(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {x.token.Refresh}}); e != nil {
			return e
		}
	}
	e := x.call(method, xBase+"/users/"+x.Owner+path, "", "Authorization", "Bearer "+x.token.Access, nil, out)
	if e == ErrAuth {
		x.token = Tokens{}
	}
	return e
}
func (x *X) Links(source, cursor string) ([]string, string, error) {
	path := map[string]string{"likes": "/liked_tweets", "bookmarks": "/bookmarks"}[source]
	if path == "" {
		return nil, "", ErrProvider
	}
	q := url.Values{"max_results": {"10"}}
	if cursor != "" {
		q.Set("pagination_token", cursor)
	}
	var r struct {
		Data []struct{ ID string }
		Meta *struct {
			Next string `json:"next_token"`
		}
		Errors []any
	}
	if e := x.request("GET", path+"?"+q.Encode(), &r); e != nil {
		return nil, "", e
	}
	if r.Meta == nil || len(r.Errors) > 0 {
		return nil, "", ErrProvider
	}
	var ids []string
	for _, p := range r.Data {
		if !id.MatchString(p.ID) {
			return nil, "", ErrProvider
		}
		ids = append(ids, p.ID)
	}
	return ids, r.Meta.Next, nil
}
func (x *X) Remove(source, post string, consent bool) error {
	if !consent || !x.cleanup || !id.MatchString(post) || source != "likes" && source != "bookmarks" {
		return ErrAuth
	}
	var r struct {
		Data struct{ Liked, Bookmarked *bool }
	}
	if e := x.request("DELETE", "/"+source+"/"+post, &r); e != nil {
		return e
	}
	result := r.Data.Liked
	if source == "bookmarks" {
		result = r.Data.Bookmarked
	}
	if result == nil || *result {
		return ErrProvider
	}
	return nil
}
