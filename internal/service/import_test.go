package service

import (
	"bytes"
	"github.com/sweeneyngo/fizz/internal/providers"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	. "github.com/sweeneyngo/fizz/internal/domain"
)

type scored struct{}

func (scored) Version() string { return "test" }
func (scored) Predict(image.Image) (Result, error) {
	p := .08
	return Result{Model: "test", Risk: &p, Confidence: .92, Label: Review}, nil
}
func picture(n int) []byte {
	im := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			im.Set(x, y, color.RGBA{20, uint8(255 * x / n), 100, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, im)
	return b.Bytes()
}
func TestImports(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.db")
	boot := func() *Server {
		s, e := Open(path, true)
		if e != nil {
			t.Fatal(e)
		}
		s.UseClassifier(scored{})
		return s
	}
	s := boot()
	defer func() { s.Close() }()
	for _, name := range []string{"admin", "member"} {
		if e := s.Invite(name, new(bytes.Buffer)); e != nil {
			t.Fatal(e)
		}
	}
	run := func(c Command, ok bool) Response {
		tx, e := s.db.Begin()
		if e != nil {
			t.Fatal(e)
		}
		actor := "member"
		if c.User == "member" {
			actor = "admin"
		}
		out, e := s.execute(tx, actor, c)
		if tx.Commit() != nil || (e == nil) != ok {
			t.Fatalf("%s expected success=%v err=%v", c.Op, ok, e)
		}
		return out
	}
	run(Command{Op: "import", Media: []byte("bad")}, false)
	run(Command{Op: "config", Value: "delegate", Enabled: true}, true)
	run(Command{Op: "connect", Value: "immich"}, true)
	run(Command{Op: "config", Value: "album", Enabled: true, Album: "Artwork", Confirm: true}, true)
	a := Command{Op: "import", Media: picture(90)}
	i := run(a, true).Items[0]
	id := i.ID
	if i.Ready() || run(a, true).Message == "" {
		t.Fatal("threshold or duplicate")
	}
	b := run(Command{Op: "import", Media: picture(180)}, true).Items[0]
	if b.Import.Similar != id {
		t.Fatal("resized candidate")
	}
	run(Command{Op: "dismiss", ID: b.ID}, true)
	run(Command{Op: "show", ID: id, User: "member"}, false)
	if len(run(Command{Op: "list", User: "member"}, true).Items) != 0 {
		t.Fatal("delegate saw imports")
	}
	run(Command{Op: "thresholds", ID: "50", Value: "40"}, false)
	run(Command{Op: "thresholds", ID: "10", Value: "80"}, true)
	if run(Command{Op: "show", ID: id}, true).Items[0].Files[0].Label != Safe {
		t.Fatal("pending threshold")
	}
	run(Command{Op: "label", Value: "NSFW", ID: id}, true)
	run(Command{Op: "thresholds", ID: "5", Value: "90"}, true)
	if len(run(Command{Op: "approve", User: "me", All: true, DryRun: true}, true).Items) != 0 {
		t.Fatal("bulk leak")
	}
	run(Command{Op: "approve", ID: id}, false)
	q := Command{Op: "queue", ID: id, Confirm: true, Album: "Artwork"}
	run(q, true)
	run(Command{Op: "cancel", ID: id}, true)
	run(q, true)
	run(Command{Op: "label", Value: "SFW", ID: id}, false)
	run(Command{Op: "simulate", Value: "album"}, true)
	run(Command{Op: "pause"}, true)
	now := time.Now().Add(time.Second)
	check := func(now time.Time, state State, n int) {
		if e := s.Tick(now); e != nil {
			t.Fatal(e)
		}
		i := run(Command{Op: "show", ID: id}, true).Items[0]
		if i.State != state || i.Attempts != n || i.Files[0].Effective() != Sensitive {
			t.Fatalf("wrong state %v %d", i.State, i.Attempts)
		}
	}
	check(now, Pending, 0)
	run(Command{Op: "resume"}, true)
	check(now, Failed, 1)
	s.Close()
	s = boot()
	check(now, Failed, 1)
	check(now.Add(time.Minute), Complete, 2)
	var count int
	if s.db.QueryRow("SELECT count(*) FROM staged").Scan(&count) != nil || count != 0 {
		t.Fatal("retained media")
	}
}

func TestPrivateImportPresence(t *testing.T) {
	u := newAccount("member")
	u.Queue["known"] = &Item{ID: "known", Import: &ImportInfo{}}
	s := new(Server)
	for _, op := range []string{"show", "approve", "label", "dismiss", "retry"} {
		check := func(id string) error { return s.command(u, "admin", Command{Op: op, ID: id}, new(Response)) }
		if a, b := check("known"), check("absent"); a == nil || b == nil || a.Error() != b.Error() {
			t.Errorf("revealed private item through %s", op)
		}
	}
	i := &Item{State: Failed, Import: &ImportInfo{}, Error: "failed transfer"}
	db, e := Open(filepath.Join(t.TempDir(), "dismiss.db"), false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	u.tx, _ = db.db.Begin()
	defer u.tx.Rollback()
	if e = db.manual(u, i, Command{Op: "dismiss"}, new(Response)); e != nil || i.Error != "" {
		t.Error("stale error after dismissal")
	}
}
func TestAPNG(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg absent")
	}
	b, e := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=64x64:rate=2:duration=1", "-f", "apng", "pipe:1").Output()
	if e != nil || !bytes.Contains(b, []byte("acTL")) {
		t.Fatal("missing animation")
	}
	if a, _, e := providers.Inspect(scored{}, b); e == nil && a.Risk != nil {
		t.Error("scored APNG cover only")
	}
}
