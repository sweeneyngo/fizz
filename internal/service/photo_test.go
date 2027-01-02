package service

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

// One liked photo that X marks as sensitive, and a library that holds at most
// one asset. X serves the small picture unless the original is requested.
type photoLibrary struct {
	t                  *testing.T
	s                  *Server
	id                 string
	full, reduced      []byte
	stored             []byte
	tag                Label
	failTag, loseReply bool
	uploads, downloads int
}

func newPhotoLibrary(t *testing.T) *photoLibrary {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), "photo.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	key := make([]byte, 32)
	if s.Invite("admin", new(bytes.Buffer)) != nil || s.EnableX(key) != nil || s.EnablePersonal(key) != nil {
		t.Fatal("setup")
	}
	s.UseClassifier(testRisk(.5))
	l := &photoLibrary{t: t, s: s, full: picture(200), reduced: picture(100)}
	s.x.transport = xTransport(func(r *http.Request) (int, string) {
		if r.URL.Host == "pbs.twimg.com" {
			l.downloads++
			if r.URL.Query().Get("name") == "orig" {
				return 200, string(l.full)
			}
			return 200, string(l.reduced)
		}
		return 200, `{"data":[{"id":"1","author_id":"4","possibly_sensitive":true,"edit_history_tweet_ids":["1"],"attachments":{"media_keys":["3_7"]}}],"includes":{"users":[{"id":"4","protected":false}],"media":[{"media_key":"3_7","type":"photo","url":"https://pbs.twimg.com/media/example.png"}]}}`
	})
	s.personalTransport = xTransport(func(r *http.Request) (int, string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/server/version":
			return 200, `{"major":4}`
		case "GET /api/users/me":
			return 200, `{"id":"owner"}`
		case "GET /api/api-keys/me":
			return 200, `{"permissions":["user.read","asset.read","asset.upload","tag.read","tag.asset","tag.create"]}`
		case "POST /api/assets":
			file, _, e := r.FormFile("assetData")
			if e != nil {
				t.Fatal(e)
			}
			data, _ := io.ReadAll(file)
			if bytes.Equal(l.stored, data) {
				return 200, `{"id":"new","status":"duplicate"}`
			}
			l.stored = data
			l.uploads++
			if l.loseReply {
				return 502, ""
			}
			return 201, `{"id":"new","status":"created"}`
		case "GET /api/assets/new":
			sum := sha1.Sum(l.stored)
			tags := "[]"
			if l.tag != "" {
				tags = `[{"id":"safe","value":"` + string(l.tag) + `"}]`
			}
			return 200, `{"tags":` + tags + `,"id":"new","ownerId":"owner","type":"IMAGE","isTrashed":false,"isOffline":false,"checksum":"` + base64.StdEncoding.EncodeToString(sum[:]) + `"}`
		case "GET /api/tags":
			return 200, `[{"id":"safe","value":"SFW"}]`
		case "PUT /api/tags/safe/assets":
			if l.failTag {
				return 503, ""
			}
			l.tag = Safe
			return 200, `[{"id":"new","success":true}]`
		}
		t.Fatal("unexpected request", r.URL.Path)
		return 500, ""
	})
	u := newAccount("admin")
	u.PersonalSeal = s.personalVault.Seal("admin", personalPurpose, personalRecord{LibraryOnly: true, Tagging: true, Connection: contracts.Personal{Origin: "https://test.invalid", Key: "mock", Owner: "owner"}})
	data, _ := json.Marshal(u)
	r := xRecord{Owner: "11", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"likes": {"1"}}}
	tx, _ := s.db.Begin()
	if _, e := tx.Exec("UPDATE users SET data=? WHERE name='admin'", data); e != nil || s.x.write(tx, "client", "mock") != nil || s.x.write(tx, "admin", r) != nil || tx.Commit() != nil {
		t.Fatal("seed")
	}
	l.run(Command{Value: "inspect"}, true)
	l.id = l.run(Command{Value: "queue"}, true).History.Rows[0].ID
	return l
}

func (l *photoLibrary) run(c Command, ok bool) Response {
	l.t.Helper()
	if c.Op == "" {
		c.Op = "x"
	}
	c.Confirm = true
	tx, _ := l.s.db.Begin()
	out, e := l.s.execute(tx, "admin", c)
	if tx.Commit() != nil || (e == nil) != ok {
		l.t.Fatal(c.Value, e)
	}
	return out
}

func (l *photoLibrary) state() string {
	l.t.Helper()
	return l.run(Command{Value: "detail", ID: l.id}, true).History.Rows[0].State
}

// Leave the cache as versions before full-size downloads did.
func (l *photoLibrary) cacheReduced() {
	l.t.Helper()
	tx, _ := l.s.db.Begin()
	full := originalKey("11", "1", contracts.XAttachment{Key: "3_7", Kind: "photo"})
	if _, e := tx.Exec("DELETE FROM x_private WHERE name=?", full); e != nil || l.s.x.storeMedia(tx, mediaKey("11", "1", "3_7", false), l.reduced) != nil || tx.Commit() != nil {
		l.t.Fatal("cache")
	}
}

// The owner's SFW label stands even when X marks the post as sensitive.
func TestSensitivePostRetry(t *testing.T) {
	l := newPhotoLibrary(t)
	l.failTag = true
	l.run(Command{Value: "resolve", ID: l.id, Label: Safe}, false)
	if l.uploads != 1 || l.tag != "" || l.state() != "failed" {
		t.Fatal("expected an upload without its tag")
	}
	l.failTag = false
	l.run(Command{Value: "retry", ID: l.id}, true)
	if l.uploads != 1 || l.downloads != 1 || l.tag != Safe || l.state() != "imported" {
		t.Fatal("retry did not finish", l.uploads, l.downloads, l.tag)
	}
	out := l.run(Command{Op: "personal", Value: "x-reconcile"}, true)
	if !strings.Contains(out.Message, "Verified 1 copies, 0 need attention") || l.state() != "imported" {
		t.Fatal(out.Message)
	}
}

// A photo previewed or scored at the reduced size is still saved in full, on
// the first tap.
func TestFullSizePhoto(t *testing.T) {
	l := newPhotoLibrary(t)
	full := l.full
	l.full = l.reduced
	l.run(Command{Value: "assess", ID: l.id}, true)
	if l.state() != "review" {
		t.Fatal("expected a review")
	}
	l.cacheReduced()
	l.full = full
	l.run(Command{Value: "resolve", ID: l.id, Label: Safe}, true)
	if l.downloads != 2 || !bytes.Equal(l.stored, full) || l.state() != "imported" {
		t.Fatal("did not save the full-size photo", l.downloads, l.state())
	}
}

// Immich already holds the reduced bytes. Finish that copy instead of failing
// because the full-size photo has another checksum.
func TestReducedUploadFinishes(t *testing.T) {
	l := newPhotoLibrary(t)
	full := l.full
	l.full = l.reduced
	l.failTag = true
	l.run(Command{Value: "resolve", ID: l.id, Label: Safe}, false)
	l.cacheReduced()
	l.full = full
	l.failTag = false
	l.run(Command{Value: "retry", ID: l.id}, true)
	if l.uploads != 1 || l.downloads != 1 || l.tag != Safe || !bytes.Equal(l.stored, l.reduced) || l.state() != "imported" {
		t.Fatal("earlier upload did not finish", l.uploads, l.downloads, l.tag)
	}
}

// Immich already holds the file, or saved it and its reply was lost. Apply the
// label the owner chose, but never replace one that is already there.
func TestDuplicateTag(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		lost          bool
		existing, tag Label
	}{
		{"untagged", "Already in Immich. Tagged as SFW.", false, "", Safe},
		{"same tag", "Already in Immich. Tagged as SFW.", false, Safe, Safe},
		{"other tag", "Already in Immich with a different SFW or NSFW tag. Nothing was changed.", false, Sensitive, Sensitive},
		{"lost reply", "Already in Immich. Tagged as SFW.", true, "", Safe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newPhotoLibrary(t)
			l.tag = tc.existing
			cmd := Command{Value: "resolve", ID: l.id, Label: Safe}
			uploads := 0
			if tc.lost {
				l.loseReply = true
				l.run(cmd, false)
				if l.state() != "failed" {
					t.Fatal("expected a failed save")
				}
				cmd = Command{Value: "retry", ID: l.id}
				uploads = 1
			} else {
				l.stored = l.full
			}
			out := l.run(cmd, true)
			row := l.run(Command{Value: "detail", ID: l.id}, true).History.Rows[0]
			if out.Message != tc.message || row.Reason != tc.message || row.State != "duplicate" || l.tag != tc.tag || l.uploads != uploads {
				t.Fatal(out.Message, row.State, row.Reason, l.tag, l.uploads)
			}
			if want := tc.tag == Safe; (row.Label == Safe) != want || (row.Label == "") == want {
				t.Fatal("history shows the wrong label", row.Label)
			}
		})
	}
}

// Another post brought the same file first. Its saved record may be wrong by
// now, or its tag may never have finished.
func TestSameFileFromAnotherPost(t *testing.T) {
	for _, tagged := range []bool{true, false} {
		l := newPhotoLibrary(t)
		l.stored = l.full
		sum := sha1.Sum(l.full)
		tx, _ := l.s.db.Begin()
		if l.s.x.write(tx, "media:admin", copyLedger{"2/3_9": {
			Direct: true, XOwner: "11", Post: "2", Key: "3_9", Author: "4", Owner: "owner", Origin: "https://test.invalid", Asset: "new",
			Digest: providers.Sum(l.full), Checksum: base64.StdEncoding.EncodeToString(sum[:]), Label: Sensitive, Verified: tagged,
		}}) != nil || tx.Commit() != nil {
			t.Fatal("seed")
		}
		out := l.run(Command{Value: "resolve", ID: l.id, Label: Safe}, true)
		if out.Message != "Already in Immich. Tagged as SFW." || l.tag != Safe || l.uploads != 0 || l.state() != "duplicate" {
			t.Fatal(tagged, out.Message, l.tag, l.uploads, l.state())
		}
	}
}

// A label from the classifier alone never changes a file Immich already has.
func TestDuplicateUnreviewed(t *testing.T) {
	l := newPhotoLibrary(t)
	l.s.UseClassifier(testRisk(1))
	l.stored = l.full
	out := l.run(Command{Value: "import", ID: l.id}, true)
	if out.Message != "Already in Immich. No new copy or tag was added." || l.tag != "" || l.uploads != 0 {
		t.Fatal(out.Message, l.tag, l.uploads)
	}
}
