package service

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/classifier"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/localimmich"
	"github.com/sweeneyngo/fizz/internal/providers"
)

func TestDestinationBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bound.db")
	s, e := Open(path, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	cfg := &localimmich.Config{Album: "shared", Users: map[string]*localimmich.User{}}
	for _, name := range []string{"admin", "member"} {
		cfg.Users[name] = &localimmich.User{ID: name, Key: "test", Tags: map[Label]string{Safe: "a", Sensitive: "b"}}
	}
	if e = s.Bind(cfg); e != nil {
		t.Fatal(e)
	}
	if s.Bind(nil) == nil {
		t.Fatal("silently switched to fixture")
	}
	cfg.Users["admin"].ID = "another"
	if s.Bind(cfg) == nil {
		t.Fatal("silently switched owner")
	}
}

// Fail only the second file's readback after its real upload returns.
type interruptedRead struct {
	providers.Destination
	second string
}

func (d *interruptedRead) Upload(owner string, data []byte) (string, error) {
	id, e := d.Destination.Upload(owner, data)
	if providers.Sum(data) == providers.Sum(providers.Fixture("sunrise")) {
		d.second = id
	}
	return id, e
}
func (d *interruptedRead) Get(id string) (providers.Asset, bool) {
	if id == d.second {
		return providers.Asset{}, false
	}
	return d.Destination.Get(id)
}

// This test requires explicit opt-in and only uses the dedicated localhost
// deployment. It leaves the generated media in the test album.
func TestLocalImmich(t *testing.T) {
	dir := os.Getenv("FIZZ_TEST_LOCAL")
	if dir == "" {
		t.Skip("local Immich not requested")
	}
	_, cfg, e := localimmich.Open(dir, filepath.Join(dir, "server.key"), false)
	if e != nil || cfg.Validate() != nil {
		t.Fatal("local config unavailable")
	}
	model, e := classifier.Open(filepath.Join(dir, "model"))
	if e != nil {
		t.Fatal(e)
	}
	defer model.Close()
	seen := map[string]bool{}
	for _, name := range []string{"admin", "member"} {
		u := newAccount(name)
		u.Immich = true
		u.X = true
		u.Sources["bookmarks"] = true
		u.Sources["likes"] = true
		u.Feed.Local = true
		u.Album = providers.Album
		u.Hashes = map[string]string{}
		u.remote = cfg.Destination(name, &u.Uploads, u.Hashes)
		if e = u.remote.Check(); e != nil {
			t.Fatal("missing identity or album role", name)
		}
		if e = u.discover(&u.Feed, model); e != nil {
			t.Fatal(e)
		}
		// The model never chooses SFW, so label the benign fixtures as the owner.
		for _, id := range []string{"101", "102", "107"} {
			for n := range u.Queue[id].Files {
				u.Queue[id].Files[n].Override = Safe
			}
		}
		// Simulate a failed tag readback and reload the persisted queue.
		u.remote.TagIDs = map[Label]string{Safe: "invalid"}
		if u.run(u.Queue["101"], u.remote) == nil || u.Uploads != 1 {
			t.Fatal("expected failure after upload")
		}
		b, e := json.Marshal(u)
		if e != nil {
			t.Fatal(e)
		}
		var restored Account
		if json.Unmarshal(b, &restored) != nil {
			t.Fatal("restore")
		}
		u = &restored
		u.remote = cfg.Destination(name, &u.Uploads, u.Hashes)
		if e = u.run(u.Queue["101"], u.remote); e != nil || u.Uploads != 1 {
			t.Fatal("retry must reuse upload", e)
		}
		fault := &interruptedRead{Destination: u.remote}
		if u.run(u.Queue["107"], fault) == nil || fault.second == "" || !u.Queue["107"].Files[0].Verified || u.Queue["107"].Files[1].Verified {
			t.Fatal("partial transfer not retained")
		}
		before := u.Uploads
		snapshot, err := json.Marshal(u)
		var retry Account
		if err != nil || json.Unmarshal(snapshot, &retry) != nil {
			t.Fatal("restore partial transfer")
		}
		u = &retry
		u.remote = cfg.Destination(name, &u.Uploads, u.Hashes)
		if e = u.run(u.Queue["107"], u.remote); e != nil || u.Uploads != before {
			t.Fatal("album transfer", e)
		}
		files := u.Queue["107"].Files
		if e = u.run(u.Queue["102"], u.remote); e != nil || u.Queue["102"].Files[0].Asset != u.Queue["101"].Files[0].Asset {
			t.Fatal("duplicate")
		}
		for _, f := range files {
			if f.Model != classifier.Version || f.Label != Review || f.Effective() != Safe || seen[f.Asset] || !valid(u.remote, u, f, true) {
				t.Fatal("owner, tag or membership mismatch")
			}
			seen[f.Asset] = true
		}
		if _, e = exec.LookPath("ffmpeg"); e != nil {
			t.Fatal("install ffmpeg for the video round trip")
		}
		clip, e := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=green:s=160x120:r=2:d=2", "-an", "-c:v", "mpeg4", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
		if e != nil {
			t.Fatal("generate clip")
		}
		f := Attachment{MIME: "video/mp4", Checksum: providers.Sum(clip), Result: providers.ClassifyVideo(model, clip, 8, 3*time.Second)}
		if f.Model != classifier.Version || f.Label != Review {
			t.Fatal("unexpected video decision", f.Result)
		}
		f.Override = Safe
		if e = transferFile(u.remote, u, &f, clip); e != nil || !f.Verified || seen[f.Asset] {
			t.Fatal("video verification", e)
		}
		seen[f.Asset] = true
		checkPreviews(t, cfg.Users[name], files[0].Asset, files[1].Asset, f.Asset)
		t.Log(name, "verified real PNG, GIF, silent MP4, duplicate and restart")
	}
}

// Use the test owner's session to independently check background media
// processing. The uploader key intentionally lacks preview permissions.
func checkPreviews(t *testing.T, user *localimmich.User, png, gif, video string) {
	t.Helper()
	h := http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer h.CloseIdleConnections()
	data, _ := json.Marshal(map[string]string{"email": user.Email, "password": user.Password})
	res, e := h.Post(localimmich.URL+"/auth/login", "application/json", bytes.NewReader(data))
	if e != nil {
		t.Fatal("login failed")
	}
	var session struct{ AccessToken, UserID string }
	e = json.NewDecoder(res.Body).Decode(&session)
	res.Body.Close()
	if e != nil || session.UserID != user.ID || session.AccessToken == "" {
		t.Fatal("test identity mismatch")
	}
	defer func() {
		req, _ := http.NewRequest("POST", localimmich.URL+"/auth/logout", nil)
		req.Header.Set("Authorization", "Bearer "+session.AccessToken)
		r, err := h.Do(req)
		if err != nil {
			t.Error("session logout failed")
			return
		}
		r.Body.Close()
		if r.StatusCode >= 300 {
			t.Error("logout rejected")
		}
	}()
	for _, path := range []string{png + "/thumbnail", gif + "/thumbnail", video + "/thumbnail", video + "/video/playback"} {
		deadline := time.Now().Add(20 * time.Second)
		for {
			req, _ := http.NewRequest("GET", localimmich.URL+"/assets/"+path, nil)
			req.Header.Set("Authorization", "Bearer "+session.AccessToken)
			r, err := h.Do(req)
			if err != nil {
				t.Fatal("preview request failed")
			}
			b, err := io.ReadAll(io.LimitReader(r.Body, 4096))
			r.Body.Close()
			if err == nil && r.StatusCode == 200 && len(b) > 32 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("preview unavailable for %s (%d)", path, r.StatusCode)
			}
			time.Sleep(time.Second)
		}
	}
}
