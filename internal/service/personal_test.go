package service

import (
	"bytes"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"image"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

type testRisk float64

func (testRisk) Version() string { return "test-risk" }
func (v testRisk) Predict(image.Image) (Result, error) {
	risk := float64(v)
	return Result{Model: v.Version(), Risk: &risk}, nil
}

func TestPersonalDestination(t *testing.T) {
	db := filepath.Join(t.TempDir(), "private.db")
	data := picture(100)
	sum := sha1.Sum(data)
	created, placed, requests := 0, false, 0
	tagged, tagID, tagValue := false, "safe", "SFW"
	uploads := 0
	failTag := true
	transport := xTransport(func(r *http.Request) (int, string) {
		requests++
		if r.URL.Host != "test.invalid" {
			t.Fatal("origin changed")
		}
		if r.URL.Path != "/api/server/version" && r.Header.Get("x-api-key") != "mock-private-key" {
			t.Fatal("missing key")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/server/version":
			return 200, `{"major":4}`
		case "GET /api/users/me":
			return 200, `{"id":"owner"}`
		case "GET /api/api-keys/me":
			return 200, `{"permissions":["user.read","album.read","album.create","albumAsset.create","asset.read","asset.upload","tag.read","tag.asset","tag.create"]}`
		case "POST /api/albums":
			created++
			fallthrough
		case "GET /api/albums/target":
			return 200, `{"id":"target","albumName":"Fizz Test","shared":false,"hasSharedLink":false,"albumUsers":[{"role":"owner","user":{"id":"owner"}}]}`
		case "GET /api/tags":
			return 200, `[{"id":"safe","value":"SFW"},{"id":"nsfw","value":"NSFW"}]`
		case "PUT /api/tags/" + tagID + "/assets":
			if failTag {
				return 503, ""
			}
			tagged = true
			return 200, `[{"id":"asset","success":true}]`
		case "POST /api/assets":
			uploads++
			return 201, `{"id":"asset","status":"created"}`
		case "GET /api/assets/asset":
			tags := "[]"
			if tagged {
				tags = `[{"id":"` + tagID + `","value":"` + tagValue + `"}]`
			}
			return 200, `{"tags":` + tags + `,"id":"asset","ownerId":"owner","type":"IMAGE","isOffline":false,"isTrashed":false,"checksum":"` + base64.StdEncoding.EncodeToString(sum[:]) + `"}`
		case "PUT /api/albums/target/assets":
			placed = true
			return 200, `[{"id":"asset","success":true}]`
		case "GET /api/albums":
			if placed {
				return 200, `[{"id":"target"}]`
			}
			return 200, "[]"
		}
		t.Fatal("unexpected provider request")
		return 500, ""
	})
	boot := func() *Server {
		s, e := Open(db, false)
		if e != nil {
			t.Fatal(e)
		}
		if s.EnablePersonal(make([]byte, 32)) != nil {
			t.Fatal("init")
		}
		s.personalTransport = transport
		return s
	}
	s := boot()
	defer func() { s.Close() }()
	for _, name := range []string{"admin", "member"} {
		if s.Invite(name, new(bytes.Buffer)) != nil {
			t.Fatal("invite")
		}
	}
	run := func(actor string, c Command, ok bool) Response {
		tx, e := s.db.Begin()
		if e != nil {
			t.Fatal(e)
		}
		out, e := s.execute(tx, actor, c)
		if tx.Commit() != nil || (e == nil) != ok {
			t.Fatalf("unexpected result %s %s %v", c.Op, c.Value, e)
		}
		b, _ := json.Marshal(out)
		var stored []byte
		if s.db.QueryRow("SELECT data FROM users WHERE name=?", actor).Scan(&stored) != nil || bytes.Contains(stored, []byte("mock-private-key")) || bytes.Contains(b, []byte("mock-private-key")) {
			t.Fatal("cleartext")
		}
		return out
	}
	connect := Command{Op: "personal", Value: "connect", Source: "https://test.invalid", PersonalKey: "mock-private-key"}
	run("admin", connect, false)
	connect.Confirm = true
	run("member", connect, false)
	if requests != 0 {
		t.Fatal("unauthorized contact")
	}
	run("admin", connect, true)
	run("admin", connect, false)
	s.Close()
	s = boot()
	run("admin", Command{Op: "personal", Value: "status"}, true)
	staged := run("admin", Command{Op: "import", Media: data}, true).Items[0]
	send := Command{Op: "personal", Value: "upload", ID: staged.ID, Confirm: true}
	run("admin", send, false)
	run("admin", Command{Op: "label", ID: staged.ID, Value: "SFW"}, true)
	run("admin", Command{Op: "personal", Value: "tags", Enabled: true, Confirm: true}, true)
	run("admin", send, false)
	if !placed || tagged {
		t.Fatal("expected a failed tag after placement")
	}
	s.Close()
	s = boot()
	failTag = false
	run("admin", Command{Op: "personal", Value: "tag", ID: staged.ID, Confirm: true}, true)
	if !tagged || uploads != 1 {
		t.Fatal("retry must not re-upload")
	}
	run("admin", send, false)
	if !placed || created != 1 {
		t.Fatal("album state")
	}
	t.Run("X attachment and source reconciliation", func(t *testing.T) {
		if s.EnableX(make([]byte, 32)) != nil {
			t.Fatal("enable")
		}
		tx, _ := s.db.Begin()
		rec := xRecord{Owner: "1", Token: contracts.Tokens{Access: "mock", Expires: time.Now().Add(time.Hour)}, IDs: map[string][]string{"likes": {"7"}, "bookmarks": {"7"}}}
		if s.x.write(tx, "admin", rec) != nil || s.x.write(tx, "client", "mock") != nil || tx.Commit() != nil {
			t.Fatal("init")
		}
		calls := 0
		state := "current"
		s.x.transport = xTransport(func(r *http.Request) (int, string) {
			calls++
			if r.URL.Host == "pbs.twimg.com" {
				return 200, string(data)
			}
			if r.URL.Query().Get("ids") != "7" {
				t.Fatal("window")
			}
			switch state {
			case "deleted":
				return 200, `{"errors":[{"resource_id":"7","type":"https://api.x.com/2/problems/resource-not-found"}]}`
			case "error":
				return 503, ""
			}
			raw := `{"data":[{"id":"7","author_id":"8","edit_history_tweet_ids":["7"],"attachments":{"media_keys":["3_4"]}}],"includes":{"users":[{"id":"8","protected":false}],"media":[{"media_key":"3_4","type":"photo","url":"https://pbs.twimg.com/media/test.png"}]}}`
			if state == "private" {
				raw = strings.Replace(raw, "false", "true", 1)
			}
			if state == "edit" {
				raw = strings.Replace(raw, `["7"]`, `["7","9"]`, 1)
			}
			return 200, raw
		})
		scan := Command{Op: "personal", Value: "x-scan", Confirm: true}
		run("member", scan, false)
		plan := run("admin", scan, true)
		if len(plan.Items) != 1 || len(plan.Items[0].Files) != 1 {
			t.Fatal(plan)
		}
		pull := Command{Op: "personal", Value: "x-import", ID: plan.Items[0].Files[0].ID}
		run("admin", pull, false)
		pull.Confirm = true
		for _, risk := range []testRisk{.01, .5} {
			s.UseClassifier(risk)
			if !strings.Contains(run("admin", pull, true).Message, "Review") || uploads != 1 {
				t.Fatal("review", risk)
			}
		}
		s.UseClassifier(testRisk(.97))
		tagID, tagValue = "nsfw", "NSFW"
		placed, tagged, failTag = false, false, true
		run("admin", pull, false)
		if uploads != 2 || !placed || tagged {
			t.Fatal("partial")
		}
		reconcile := Command{Op: "personal", Value: "x-reconcile", Confirm: true}
		run("admin", reconcile, true)
		failTag = false
		run("admin", pull, true)
		run("admin", pull, true)
		if uploads != 2 || !tagged {
			t.Fatal("retry")
		}
		if !strings.Contains(run("admin", Command{Op: "personal", Value: "x-verify", Confirm: true}, true).Message, "1 NSFW") {
			t.Fatal("verification")
		}
		for _, v := range []string{"current", "edit", "private", "deleted", "error"} {
			state = v
			got := run("admin", reconcile, state != "error")
			if state == "current" && !strings.Contains(got.Message, "Verified 1") || state != "current" && state != "error" && !strings.Contains(got.Message, "Review now") {
				t.Fatal(state, got.Message)
			}
		}
		run("admin", pull, false)
		run("admin", Command{Op: "personal", Value: "disconnect", Confirm: true}, true)
		run("admin", connect, true)
		if created != 1 {
			t.Error("reconnect created a different album")
		}
		library := Command{Op: "personal", Value: "library"}
		run("admin", library, false)
		library.Confirm = true
		tagged = false
		run("admin", library, false)
		if !strings.Contains(run("admin", Command{Op: "personal", Value: "status"}, true).Message, "Fizz Test") {
			t.Fatal("failed change replaced connection")
		}
		tagged = true
		run("admin", library, true)
		run("admin", Command{Op: "personal", Value: "test", Confirm: true}, false)
		if h := run("admin", Command{Op: "x", Value: "history"}, true).History; len(h.Rows) != 1 || h.Rows[0].Destination != "library" {
			t.Fatal("old history destination")
		}
		placed = false
		run("admin", Command{Op: "personal", Value: "x-verify", Confirm: true}, true)
		run("admin", Command{Op: "personal", Value: "disconnect", Confirm: true}, true)
		run("admin", connect, true)
		if created != 1 || uploads != 2 || !strings.Contains(run("admin", Command{Op: "personal", Value: "status"}, true).Message, "library") {
			t.Fatal("library tracking lost")
		}
		run("admin", Command{Op: "x", Value: "disconnect"}, true)
		tx, _ = s.db.Begin()
		rec.Owner = "99"
		if s.x.write(tx, "admin", rec) != nil || tx.Commit() != nil {
			t.Fatal("switch")
		}
		before := calls
		run("admin", reconcile, false)
		if calls != before {
			t.Fatal("cross-account lookup")
		}
	})

	run("admin", Command{Op: "personal", Value: "disconnect", Confirm: true}, true)
	run("admin", Command{Op: "personal", Value: "status"}, false)
}

func TestScoreNeverSelectsSFW(t *testing.T) {
	u := newAccount("admin")
	for risk, want := range map[float64]Label{0: Review, .05: Review, .899: Review, .9: Sensitive, 1: Sensitive} {
		f := Attachment{Result: Result{Risk: &risk, Label: Safe}}
		if u.decide(&f); f.Label != want {
			t.Fatal(risk, f.Label)
		}
	}
	f := Attachment{Result: Result{Label: Safe}}
	if u.decide(&f); f.Label != Review {
		t.Fatal("missing score labelled")
	}
}
