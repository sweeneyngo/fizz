package contracts

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/domain"
)

// Only an expanded, current, public post can supply a download target.
// API visibility alone never establishes a right to copy.
type XAttachment struct {
	Key, Kind      string
	DurationMS     int64
	target, poster string
	smaller        []string
}
type XPost struct {
	ID, Author, State           string
	Text, DisplayName, Username string `json:"-"`
	Sensitive                   bool
	Files                       []XAttachment
}
type xAuthor struct {
	Name, Username string
	ID             string
	Protected      *bool
	Withheld       any
}
type xExpanded struct {
	Data []struct {
		ID, Text    string
		Author      string   `json:"author_id"`
		Versions    []string `json:"edit_history_tweet_ids"`
		Sensitive   bool     `json:"possibly_sensitive"`
		Withheld    any
		References  []struct{ Type string } `json:"referenced_tweets"`
		Attachments struct {
			Keys []string `json:"media_keys"`
		}
	}
	Includes struct {
		Users []xAuthor
		Media []struct {
			Key        string `json:"media_key"`
			Type, URL  string
			Poster     string `json:"preview_image_url"`
			DurationMS int64  `json:"duration_ms"`
			Variants   []struct {
				URL  string
				Rate int    `json:"bit_rate"`
				MIME string `json:"content_type"`
			}
		}
	}
	Errors []struct {
		Resource string `json:"resource_id"`
		Type     string
	}
}

const LongClipMS = 360000

var mediaKey = regexp.MustCompile("^[0-9]{1,5}_[0-9]{1,20}$")

func (x *X) Lookup(ids []string) (map[string]XPost, error) {
	return x.lookup(ids, nil, nil)
}

// LookupLong avoids buying every user expansion just to retry long videos.
// Always recheck authors of tracked copies. Unexpanded posts stay unknown.
func (x *X) LookupLong(ids []string, tracked map[string]bool, reserve func(int) bool) (map[string]XPost, error) {
	if tracked == nil || reserve == nil {
		return nil, ErrProvider
	}
	return x.lookup(ids, tracked, reserve)
}
func (x *X) lookup(ids []string, tracked map[string]bool, reserve func(int) bool) (map[string]XPost, error) {
	if len(ids) == 0 || len(ids) > 20 {
		return nil, ErrProvider
	}
	results := map[string]XPost{}
	for _, id := range ids {
		if !numeric.MatchString(id) || results[id].ID != "" {
			return nil, ErrProvider
		}
		results[id] = XPost{ID: id, State: "unknown"}
	}
	q := url.Values{"ids": {strings.Join(ids, ",")}, "expansions": {"author_id,attachments.media_keys"}, "tweet.fields": {"attachments,author_id,edit_history_tweet_ids,possibly_sensitive,referenced_tweets,withheld"}, "user.fields": {"name,username,protected,withheld"}, "media.fields": {"media_key,type,url,variants,duration_ms,preview_image_url"}}
	if reserve != nil {
		q.Set("expansions", "attachments.media_keys")
		q.Del("user.fields")
	}
	var r xExpanded
	if err := x.get("/tweets?"+q.Encode(), &r); err != nil {
		return nil, err
	}
	// Count the objects returned, even when review later excludes a post.
	for _, p := range r.Data {
		x.observed(XPostRead, p.ID)
	}
	for _, u := range r.Includes.Users {
		x.observed(XUserRead, u.ID)
	}
	for _, m := range r.Includes.Media {
		x.observed(XMediaRead, m.Key)
	}
	if reserve != nil {
		long := map[string]bool{}
		for _, m := range r.Includes.Media {
			if m.Type == "video" && m.DurationMS >= LongClipMS {
				long[m.Key] = true
			}
		}
		authors := map[string]bool{}
		for _, p := range r.Data {
			needed := tracked[p.ID]
			for _, k := range p.Attachments.Keys {
				needed = needed || long[k]
			}
			if needed && results[p.ID].ID != "" && numeric.MatchString(p.Author) {
				authors[p.Author] = true
			}
		}
		r.Includes.Users = nil
		if len(authors) > 0 {
			if !reserve(len(authors)) {
				return nil, errors.New("insufficient local budget for author checks")
			}
			keys := make([]string, 0, len(authors))
			for k := range authors {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			var users struct{ Data []xAuthor }
			if e := x.get("/users?"+url.Values{"ids": {strings.Join(keys, ",")}, "user.fields": {"protected,withheld"}}.Encode(), &users); e != nil {
				return nil, e
			}
			for _, u := range users.Data {
				x.observed(XUserRead, u.ID)
			}
			r.Includes.Users = users.Data
		}
	}
	for _, problem := range r.Errors {
		if results[problem.Resource].ID != "" && (strings.HasSuffix(problem.Type, "/resource-not-found") || strings.HasSuffix(problem.Type, "/not-authorized-for-resource")) {
			results[problem.Resource] = XPost{ID: problem.Resource, State: "unavailable"}
		}
	}
	for _, p := range r.Data {
		if results[p.ID].State != "unknown" {
			return nil, ErrProvider
		}
		post := XPost{ID: p.ID, Author: p.Author, Sensitive: p.Sensitive, State: "unknown"}
		var creator xAuthor
		public, private := false, false
		for _, a := range r.Includes.Users {
			if a.ID != p.Author || !numeric.MatchString(a.ID) {
				continue
			}
			if public || private {
				return nil, ErrProvider
			}
			if a.Protected != nil {
				private = *a.Protected || a.Withheld != nil
				public = !private
				creator = a
			}
		}
		repost := false
		for _, ref := range p.References {
			if ref.Type == "retweeted" || ref.Type == "quoted" {
				repost = true
			}
		}
		switch {
		case private || p.Withheld != nil:
			post.State = "restricted"
		case !public || len(p.Versions) == 0:
		case p.Versions[len(p.Versions)-1] != p.ID:
			post.State = "edited"
		case repost:
			post.State = "reference"
		case len(p.Attachments.Keys) == 0:
			post.State = "no-media"
		default:
			seen := map[string]bool{}
			for _, key := range p.Attachments.Keys {
				if !mediaKey.MatchString(key) || seen[key] {
					return nil, ErrProvider
				}
				seen[key] = true
				for _, m := range r.Includes.Media {
					if m.Key != key {
						continue
					}
					f := XAttachment{Key: key, Kind: m.Type, DurationMS: m.DurationMS}
					switch m.Type {
					case "photo":
						f.target = m.URL
						f.poster = m.URL
					case "video", "animated_gif":
						f.poster = m.Poster
						sort.SliceStable(m.Variants, func(i, j int) bool { return m.Variants[i].Rate > m.Variants[j].Rate })
						for _, v := range m.Variants {
							if v.MIME == "video/mp4" && allowedMedia(v.URL, m.Type) {
								if f.target == "" {
									f.target = v.URL
								} else if len(f.smaller) < 4 {
									f.smaller = append(f.smaller, v.URL)
								}
							}
						}
					}
					if allowedMedia(f.target, f.Kind) {
						post.Files = append(post.Files, f)
					}
					break
				}
			}
			if len(post.Files) == len(p.Attachments.Keys) {
				post.State = "public"
				post.Text = p.Text
				post.DisplayName, post.Username = creator.Name, creator.Username
			} else {
				post.Files = nil
			}
		}
		results[p.ID] = post
	}
	return results, nil
}

func allowedMedia(raw, kind string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawPath != "" || strings.Contains(u.Path, "..") {
		return false
	}
	if kind == "photo" {
		return u.Host == "pbs.twimg.com" && strings.HasPrefix(u.Path, "/media/")
	}
	return (kind == "video" || kind == "animated_gif") && u.Host == "video.twimg.com" && strings.HasSuffix(u.Path, ".mp4") && (strings.HasPrefix(u.Path, "/ext_tw_video/") || strings.HasPrefix(u.Path, "/amplify_video/") || strings.HasPrefix(u.Path, "/tweet_video/"))
}

var errOversize = errors.New("X media exceeds 128 MiB")
var errNotFound = errors.New("media HTTP 404")

// No OAuth headers, cookies, redirect following or user-supplied URLs.
func (f XAttachment) Download(t http.RoundTripper) ([]byte, error) {
	if f.Kind == "photo" {
		return f.photo(t)
	}
	for _, raw := range append([]string{f.target}, f.smaller...) {
		f.target = raw
		data, e := f.fetch(t)
		if e != errOversize {
			return data, e
		}
	}
	return nil, errOversize
}

// X serves a reduced copy of a photo unless the URL names a size. Only use
// the next size when this one doesn't exist, never after a temporary failure.
func (f XAttachment) photo(t http.RoundTripper) ([]byte, error) {
	u, e := url.Parse(f.target)
	if e != nil {
		return nil, ErrProvider
	}
	var data []byte
	for _, size := range []string{"orig", "large"} {
		q := u.Query()
		q.Set("name", size)
		u.RawQuery = q.Encode()
		f.target = u.String()
		data, e = f.fetch(t)
		if e != errNotFound && e != errOversize {
			break
		}
	}
	return data, e
}
func (f XAttachment) fetch(t http.RoundTripper) ([]byte, error) {
	if t == nil || !allowedMedia(f.target, f.Kind) {
		return nil, ErrProvider
	}
	return fetchMedia(t, f.target, f.Kind, domain.MaxImport, 90*time.Second)
}

// Never fall back to the original for an automatic thumbnail request.
var posterPath = regexp.MustCompile(`^/(media|ext_tw_video_thumb|amplify_video_thumb|tweet_video_thumb)/[a-zA-Z0-9_/-]+[.](jpg|jpeg|png)$`)

func (f XAttachment) Thumbnail(t http.RoundTripper) ([]byte, error) {
	u, err := url.Parse(f.poster)
	if err != nil || t == nil || u.Scheme != "https" || u.Host != "pbs.twimg.com" || u.User != nil || u.Fragment != "" || u.RawPath != "" || !posterPath.MatchString(u.Path) {
		return nil, ErrProvider
	}
	ext := u.Path[strings.LastIndexByte(u.Path, '.'):]
	u.Path = strings.TrimSuffix(u.Path, ext)
	u.RawQuery = "format=jpg&name=small"
	return fetchMedia(t, u.String(), "photo", 512<<10, 10*time.Second)
}

func fetchMedia(t http.RoundTripper, raw, kind string, limit int, timeout time.Duration) ([]byte, error) {
	h := http.Client{Timeout: timeout, Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := h.Get(raw)
	if e != nil {
		return nil, ErrProvider
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("media HTTP %d", res.StatusCode)
	}
	if res.ContentLength > int64(limit) {
		return nil, errOversize
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if len(data) > limit {
		return nil, errOversize
	}
	if e != nil || len(data) < 12 {
		return nil, ErrProvider
	}
	mime := http.DetectContentType(data)
	if kind == "photo" {
		if mime != "image/jpeg" && mime != "image/png" {
			return nil, ErrProvider
		}
	} else if mime != "video/mp4" && string(data[4:12]) != "ftypisom" {
		return nil, errors.New("unrecognized MP4 header")
	}
	return data, nil
}

// SavedPost is only for the owner's encrypted database. Full media targets
// never enter browser responses, logs, or unencrypted history.
type SavedPost struct {
	ID, Author, Text, Name, Handle string
	Sensitive                      bool
	Files                          []savedFile
}
type savedFile struct {
	Key, Kind, Target, Poster string
	Smaller                   []string
	DurationMS                int64
}

func (p XPost) Snapshot() SavedPost {
	if p.State != "public" {
		return SavedPost{}
	}
	out := SavedPost{ID: p.ID, Author: p.Author, Text: p.Text, Name: p.DisplayName, Handle: p.Username, Sensitive: p.Sensitive}
	for _, f := range p.Files {
		out.Files = append(out.Files, savedFile{f.Key, f.Kind, f.target, f.poster, f.smaller, f.DurationMS})
	}
	return out
}
func (p SavedPost) Restore() (XPost, error) {
	if !numeric.MatchString(p.ID) || !numeric.MatchString(p.Author) || len(p.Files) == 0 {
		return XPost{}, ErrProvider
	}
	post := XPost{ID: p.ID, Author: p.Author, Text: p.Text, DisplayName: p.Name, Username: p.Handle, Sensitive: p.Sensitive, State: "public"}
	for _, f := range p.Files {
		if !mediaKey.MatchString(f.Key) || !allowedMedia(f.Target, f.Kind) {
			return XPost{}, ErrProvider
		}
		post.Files = append(post.Files, XAttachment{Key: f.Key, Kind: f.Kind, DurationMS: f.DurationMS, target: f.Target, poster: f.Poster, smaller: f.Smaller})
	}
	return post, nil
}
