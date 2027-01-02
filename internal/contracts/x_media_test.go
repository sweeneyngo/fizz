package contracts

import (
	"github.com/sweeneyngo/fizz/internal/providers"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestExpandedPosts(t *testing.T) {
	const valid = `{"data":[{"id":"8","author_id":"2","edit_history_tweet_ids":["8"],"attachments":{"media_keys":["3_1","7_2"]}}],"includes":{"users":[{"id":"2","protected":false}],"media":[{"media_key":"3_1","type":"photo","url":"https://pbs.twimg.com/media/test.png"},{"media_key":"7_2","type":"video","variants":[{"content_type":"video/mp4","bit_rate":120,"url":"https://video.twimg.com/ext_tw_video/high.mp4"},{"content_type":"video/mp4","bit_rate":100,"url":"https://video.twimg.com/ext_tw_video/low.mp4"}]}]}}`
	x := X{Owner: "4"}
	x.Restore(Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)})
	for _, tc := range []struct{ from, to, want string }{
		{"nothing", "", "public"}, {`"protected":false`, `"protected":true`, "restricted"}, {`"protected":false`, `"x":false`, "unknown"},
		{`["8"]`, `["8","9"]`, "edited"}, {"pbs.twimg.com", "localhost", "unknown"}, {`"author_id"`, `"withheld":{},"author_id"`, "restricted"},
		{`"author_id"`, `"referenced_tweets":[{"type":"retweeted"}],"author_id"`, "reference"},
	} {
		x.Transport = fake(func(r *http.Request) (int, string) {
			if r.URL.Host != "api.x.com" || r.URL.Path != "/2/tweets" || r.Header.Get("Authorization") != "Bearer mock" || r.URL.Query().Get("ids") != "8,9" {
				t.Fatal("unexpected lookup")
			}
			return 200, strings.Replace(valid, tc.from, tc.to, 1)
		})
		posts, e := x.Lookup([]string{"8", "9"})
		if e != nil || posts["8"].State != tc.want || posts["9"].State != "unknown" {
			t.Fatalf("%s %v %v", tc.want, posts, e)
		}
		files := posts["8"].Files
		if tc.want != "public" {
			if len(files) > 0 {
				t.Fatal("unsafe files")
			}
			continue
		}
		if len(files) != 2 || !strings.HasSuffix(files[1].target, "high.mp4") {
			t.Fatal(files)
		}
		b, e := files[0].Download(fake(func(r *http.Request) (int, string) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				t.Fatal("credential leak")
			}
			return 200, string(providers.Fixture("landscape"))
		}))
		if e != nil || len(b) == 0 {
			t.Fatal("download")
		}
		for _, code := range []int{302, 403, 200} {
			if _, err := files[0].Download(fake(func(*http.Request) (int, string) { return code, "<html>bad response</html>" })); err == nil {
				t.Fatal("bad download")
			}
		}
	}
}

func TestIsomMP4(t *testing.T) {
	f := XAttachment{Kind: "video", target: "https://video.twimg.com/ext_tw_video/clip.mp4"}
	_, e := f.Download(fake(func(*http.Request) (int, string) { return 200, "\000\000\000\030ftypisom0000isomavc1" }))
	if e != nil {
		t.Fatal("rejected ISO MP4 before decode")
	}
}

func TestLongLookup(t *testing.T) {
	x := X{Owner: "1"}
	x.Restore(Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)})
	x.Transport = fake(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/2/tweets":
			if strings.Contains(r.URL.Query().Get("expansions"), "author_id") {
				t.Fatal("unexpected expansion")
			}
			return 200, `{"data":[{"id":"1","author_id":"4","edit_history_tweet_ids":["1"],"attachments":{"media_keys":["7_7"]}},{"id":"2","author_id":"5","edit_history_tweet_ids":["2"]},{"id":"3","author_id":"6","edit_history_tweet_ids":["3"]}],"includes":{"media":[{"media_key":"7_7","type":"video","duration_ms":480000,"variants":[{"content_type":"video/mp4","url":"https://video.twimg.com/ext_tw_video/mock.mp4"}]}]}}`
		case "/2/users":
			if r.URL.Query().Get("ids") != "4,5" {
				t.Fatal("wrong authors")
			}
			return 200, `{"data":[{"id":"4","protected":false},{"id":"5","protected":true}]}`
		}
		t.Fatal("unexpected call")
		return 500, ""
	})
	ids := []string{"1", "2", "3"}
	tracked := map[string]bool{"2": true}
	if _, e := x.LookupLong(ids, tracked, func(int) bool { return false }); e == nil {
		t.Fatal("missing reserve")
	}
	posts, e := x.LookupLong(ids, tracked, func(n int) bool { return n == 2 })
	if e != nil || posts["1"].State != "public" || posts["2"].State != "restricted" || posts["3"].State != "unknown" {
		t.Fatal(posts, e)
	}
}

func TestNoPosterFallback(t *testing.T) {
	for _, raw := range []string{"", "https://evil.invalid/media/a.jpg", "https://pbs.twimg.com@evil.invalid/media/a.jpg", "https://pbs.twimg.com/media/%2e%2e/a.jpg", "http://pbs.twimg.com/media/a.jpg", "https://pbs.twimg.com/media/a.mp4"} {
		f := XAttachment{poster: raw, Kind: "photo", target: "https://pbs.twimg.com/media/original.jpg"}
		if _, err := f.Thumbnail(fake(func(*http.Request) (int, string) { t.Fatal("non-poster URL used"); return 500, "" })); err == nil {
			t.Error("invalid poster accepted")
		}
	}
	f := XAttachment{poster: "https://pbs.twimg.com/media/example.jpg?name=orig"}
	_, err := f.Thumbnail(fake(func(r *http.Request) (int, string) {
		if r.URL.String() != "https://pbs.twimg.com/media/example?format=jpg&name=small" {
			t.Error("unexpected size")
		}
		return 200, strings.Repeat("a", 513<<10)
	}))
	if err != errOversize {
		t.Error("oversized poster")
	}
}

func TestPhotoSize(t *testing.T) {
	for _, tc := range []struct {
		name, asked string
		status      map[string]int
	}{
		{"original", "orig", map[string]int{"orig": 200}},
		{"no original", "orig large", map[string]int{"orig": 404, "large": 200}},
		{"missing", "orig large", map[string]int{"orig": 404, "large": 404}},
		{"temporary failure", "orig", map[string]int{"orig": 503}},
	} {
		f := XAttachment{Kind: "photo", target: "https://pbs.twimg.com/media/example.jpg"}
		var asked []string
		last := 0
		_, err := f.Download(fake(func(r *http.Request) (int, string) {
			if r.URL.Host != "pbs.twimg.com" || r.URL.Path != "/media/example.jpg" {
				t.Error("unexpected photo URL", r.URL)
			}
			size := r.URL.Query().Get("name")
			asked = append(asked, size)
			last = tc.status[size]
			return last, string(providers.Fixture("landscape"))
		}))
		if strings.Join(asked, " ") != tc.asked || (err == nil) != (last == 200) {
			t.Error(tc.name, asked, err)
		}
	}
}
