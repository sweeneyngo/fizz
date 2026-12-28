// fizz-local is the one-time local test account bootstrap, separate from the server.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/localimmich"
	"io"
	"log"
	"net/http"
	"os/exec"
	"time"
)

type body = map[string]any

var client = http.Client{Transport: &http.Transport{}, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func call(method, path, token string, input, out any) int {
	var b []byte
	if input != nil {
		b, _ = json.Marshal(input)
	}
	req, _ := http.NewRequest(method, localimmich.URL+path, bytes.NewReader(b))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	r, e := client.Do(req)
	if e != nil {
		log.Fatal("local Immich unavailable")
	}
	defer r.Body.Close()
	if r.StatusCode >= 200 && r.StatusCode < 300 && out != nil {
		if json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(out) != nil {
			log.Fatal("invalid response at ", path)
		}
	}
	return r.StatusCode
}
func require(code int, what string) {
	if code < 200 || code >= 300 {
		log.Fatalf("%s failed (HTTP %d)", what, code)
	}
}
func main() {
	dir := flag.String("dir", ".", "private local state")
	key := flag.String("key", "", "server key file")
	copyFor := flag.String("copy-password", "", "copy a test login password to the Mac clipboard")
	inspect := flag.Bool("inspect", false, "read back both users' shared album")
	flag.Parse()
	db, c, e := localimmich.Open(*dir, *key, *copyFor == "" && !*inspect)
	if e != nil {
		log.Fatal("cannot open private setup")
	}
	if *inspect {
		if c.Validate() != nil {
			log.Fatal("invalid local configuration")
		}
		for _, name := range []string{"admin", "member"} {
			user := c.Users[name]
			api := c.Destination(name, new(int), map[string]string{})
			if api.Check() != nil {
				log.Fatal("identity or album role mismatch")
			}
			var albums []struct {
				ID         string
				AssetCount int
			}
			req, _ := http.NewRequest("GET", localimmich.URL+"/albums", nil)
			req.Header.Set("x-api-key", user.Key)
			res, e := client.Do(req)
			if e != nil {
				log.Fatal("local Immich unavailable")
			}
			require(res.StatusCode, "album list")
			if json.NewDecoder(res.Body).Decode(&albums) != nil {
				log.Fatal("invalid album response")
			}
			res.Body.Close()
			found := false
			for _, a := range albums {
				if a.ID == c.Album {
					found = true
					fmt.Printf("%s has editor access to Artwork, %d assets, album %s\n", name, a.AssetCount, a.ID)
				}
			}
			if !found {
				log.Fatal("album not visible")
			}
		}
		return
	}
	if *copyFor != "" {
		u := c.Users[*copyFor]
		if u == nil {
			log.Fatal("choose admin or member")
		}
		cmd := exec.Command("/usr/bin/pbcopy")
		cmd.Stdin = bytes.NewBufferString(u.Password)
		if cmd.Run() != nil {
			log.Fatal("clipboard unavailable")
		}
		fmt.Println("Copied password for", u.Email)
		return
	}
	save := func() {
		if db.Save(c) != nil {
			log.Fatal("cannot save local setup")
		}
	}
	var v struct{ Major, Minor, Patch int }
	require(call("GET", "/server/version", "", nil, &v), "server version")
	if v.Major != 4 {
		log.Fatal("expected Immich 4")
	}
	sessions := map[string]string{}
	for _, name := range []string{"admin", "member"} {
		u := c.Users[name]
		creds := body{"email": u.Email, "password": u.Password}
		var me struct{ UserID, AccessToken string }
		code := call("POST", "/auth/login", "", creds, &me)
		if code == 401 && u.ID == "" {
			create := body{"email": u.Email, "name": "Fizz " + name, "password": u.Password}
			path := "/auth/admin-sign-up"
			if name == "member" {
				path = "/admin/users"
				create["shouldChangePassword"] = false
				create["notify"] = false
			}
			require(call("POST", path, sessions["admin"], create, nil), "create "+name)
			code = call("POST", "/auth/login", "", creds, &me)
		}
		require(code, "login "+name)
		if me.UserID == "" || me.AccessToken == "" || u.ID != "" && u.ID != me.UserID {
			log.Fatal("test identity changed")
		}
		u.ID = me.UserID
		sessions[name] = me.AccessToken
		save()
		if len(u.Tags) != 2 {
			var tags []struct{ ID, Value string }
			require(call("PUT", "/tags", me.AccessToken, body{"tags": []string{"SFW", "NSFW"}}, &tags), "tags")
			u.Tags = map[Label]string{}
			for _, tag := range tags {
				u.Tags[Label(tag.Value)] = tag.ID
			}
			if u.Tags[Safe] == "" || u.Tags[Sensitive] == "" {
				log.Fatal("missing tags")
			}
			save()
		}
		if u.Key == "" {
			var result struct{ Secret string }
			require(call("POST", "/api-keys", me.AccessToken, body{"name": "Fizz local", "permissions": []string{"user.read", "album.read", "albumAsset.create", "asset.upload", "asset.read", "tag.read", "tag.asset"}}, &result), "scoped key")
			if result.Secret == "" {
				log.Fatal("missing API key")
			}
			u.Key = result.Secret
			save()
		}
	}
	if c.Album == "" {
		var album struct{ ID string }
		require(call("POST", "/albums", sessions["admin"], body{"albumName": "Artwork", "albumUsers": []body{{"userId": c.Users["member"].ID, "role": "editor"}}}, &album), "shared album")
		if album.ID == "" {
			log.Fatal("missing album")
		}
		c.Album = album.ID
		save()
	}
	for _, token := range sessions {
		require(call("POST", "/auth/logout", token, nil, nil), "end setup session")
	}
	fmt.Printf("Immich %d.%d.%d, two test accounts, Artwork album %s\n", v.Major, v.Minor, v.Patch, c.Album)
}
