package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/classifier"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/localimmich"
)

// The only installed state read here is the local test configuration and
// model. Each run gets a fresh vault key, database, port and CLI sessions.
func TestLocalRecovery(t *testing.T) {
	src := os.Getenv("FIZZ_TEST_LOCAL")
	if src == "" {
		t.Skip("requires the dedicated local Immich stack")
	}
	_, cfg, err := localimmich.Open(src, filepath.Join(src, "server.key"), false)
	if err != nil || cfg.Validate() != nil {
		t.Fatal("local accounts unavailable")
	}
	users := []string{"admin", "member"}
	for _, name := range users {
		if cfg.Users[name].Email != "fizz-"+name+"@example.com" {
			t.Fatal("expected fixture account")
		}
	}
	bin := t.TempDir()
	build := exec.Command("go", "build", "-o", bin, "../../cmd/fizz", "../../cmd/fizz-server")
	if err := build.Run(); err != nil {
		t.Fatal("build", err)
	}
	install := func() string {
		dir := t.TempDir()
		if os.CopyFS(filepath.Join(dir, "model"), os.DirFS(filepath.Join(src, "model"))) != nil {
			t.Fatal("model install")
		}
		return dir
	}
	dir := install()
	key := filepath.Join(t.TempDir(), "key")
	store, _, err := localimmich.Open(dir, key, true)
	if err != nil || store.Save(cfg) != nil {
		t.Fatal("create test vault")
	}
	args := func() []string {
		return []string{"--db", filepath.Join(dir, "test.db"), "--local-immich", dir, "--key", key}
	}
	server := filepath.Join(bin, "fizz-server")
	invite := func() {
		for _, user := range users {
			cmd := exec.Command(server, append(args(), "--invite", user, "--out", filepath.Join(dir, user+".invite"))...)
			if cmd.Run() != nil {
				t.Fatal("invite failed")
			}
		}
	}
	listen, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listen.Addr().String()
	listen.Close()
	if address == "127.0.0.1:18787" {
		t.Fatal("reserved live port")
	}
	url := "http://" + address
	start := func() func() {
		cmd := exec.Command(server, append(args(), "--listen", address)...)
		if cmd.Start() != nil {
			t.Fatal("server start")
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		stopped := false
		stop := func() {
			if stopped {
				return
			}
			stopped = true
			cmd.Process.Kill()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("server stop")
			}
		}
		t.Cleanup(stop)
		client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: time.Second}
		for range 100 {
			select {
			case <-done:
				stopped = true
				t.Fatal("unexpected server exit")
			default:
			}
			resp, e := client.Get(url + "/healthz")
			if e == nil {
				resp.Body.Close()
				if resp.StatusCode == 204 {
					return stop
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("startup timeout")
		return nil
	}
	homes := t.TempDir()
	call := func(user, line string, ok bool) Response {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(bin, "fizz"), append(strings.Fields(line), "--json")...)
		cmd.Env = append(os.Environ(), "FIZZ_URL="+url, "FIZZ_HOME="+filepath.Join(homes, user))
		if line == "login" {
			invite, e := os.ReadFile(filepath.Join(dir, user+".invite"))
			if e != nil {
				t.Fatal("read invite")
			}
			cmd.Stdin = bytes.NewReader(invite)
		}
		raw, e := cmd.Output()
		if (e == nil) != ok || ctx.Err() != nil {
			t.Fatal(user, line, "unexpected result", e)
		}
		var out Response
		if ok && len(raw) > 0 && json.Unmarshal(raw, &out) != nil {
			t.Fatal("invalid response", line)
		}
		return out
	}
	login := func() {
		for _, user := range users {
			call(user, "login", true)
			call(user, "login", false)
			call(user, "immich-check", true)
			call(user, "x status", false)
			call(user, "personal status", false)
		}
	}
	invite()
	stop := start()
	login()
	for _, user := range users {
		for _, line := range []string{"connect x", "connect immich", "config sync --source likes --enabled", "config sync --source bookmarks --enabled", "config album --album Artwork --enabled --confirm", "sync", "sync"} {
			call(user, line, true)
		}
		if len(call(user, "show 101", true).Items[0].Sources) != 2 {
			t.Fatal("overlap")
		}
		call(user, "dismiss 105", true)
	}
	call("member", "list --user admin", false)
	call("admin", "list --user member", false)
	call("member", "config delegate --enabled", true)
	if call("member", "status", true).Status[0].Classifier != classifier.Version {
		t.Fatal("installed classifier unavailable")
	}
	call("admin", "approve 107 --user member", false)
	for _, file := range []string{"1", "2"} {
		call("admin", "label 107 SFW --file "+file, true)
		call("admin", "label 107 SFW --user member --file "+file, true)
	}
	call("admin", "approve 107 --user member", true)
	call("member", "config delegate --disabled", true)
	call("admin", "list --user member", false)
	call("member", "config album --disabled", true)
	call("member", "approve 101", false)
	call("admin", "approve 107", true)
	states := map[string]Status{}
	ids := map[string]string{}
	for _, user := range users {
		st := call(user, "status", true).Status[0]
		if st.Classifier != classifier.Version || st.Assets != 2 || st.Uploads != 2 || st.Cleanup || st.Poll || st.Delegate || st.Destination != "local-immich" {
			t.Fatal("unexpected status", user)
		}
		states[user] = st
		for _, f := range call(user, "show 107", true).Items[0].Files {
			if !f.Verified || f.Asset == "" || ids[f.Asset] != "" {
				t.Fatal("shared owner or failed transfer")
			}
			ids[f.Asset] = user
		}
	}
	stop()
	t.Log("two users, four distinct owned attachments, consent and opt-out verified")
	copyPrivate := func(from, to string) {
		data, e := os.ReadFile(from)
		if e != nil || os.WriteFile(to, data, 0600) != nil {
			t.Fatal("private backup")
		}
	}
	backup := t.TempDir()
	keyBackup := filepath.Join(t.TempDir(), "backup-key")
	copyPrivate(key, keyBackup)
	for _, file := range []string{"immich.enc", "test.db"} {
		copyPrivate(filepath.Join(dir, file), filepath.Join(backup, file))
	}
	dir = install()
	for _, file := range []string{"immich.enc", "test.db"} {
		copyPrivate(filepath.Join(backup, file), filepath.Join(dir, file))
	}
	key = filepath.Join(t.TempDir(), "restore-key")
	if os.WriteFile(key, make([]byte, 32), 0600) != nil {
		t.Fatal("test key")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, e := exec.CommandContext(ctx, server, append(args(), "--listen", address)...).CombinedOutput()
	if e == nil || !bytes.Contains(raw, []byte("cannot load local Immich config")) {
		t.Fatal("wrong key did not fail closed")
	}
	copyPrivate(keyBackup, key)
	invite()
	stop = start()
	for _, user := range users {
		call(user, "status", false)
	}
	login()
	for _, user := range users {
		st := call(user, "status", true).Status[0]
		if st.Album != states[user].Album || st.Assets != 2 || st.Uploads != 2 || st.Delegate || st.Poll || st.Classifier != classifier.Version {
			t.Fatal("settings not restored")
		}
		if call(user, "show 105", true).Items[0].State != Dismissed {
			t.Fatal("decision lost")
		}
		for _, f := range call(user, "show 107", true).Items[0].Files {
			if ids[f.Asset] != user || !f.Verified {
				t.Fatal("asset changed")
			}
			delete(ids, f.Asset)
		}
		call(user, "approve 107", false)
	}
	if len(ids) != 0 {
		t.Fatal("missing attachments")
	}
	call("admin", "list --user member", false)
	call("member", "approve 101", false)
	call("member", "config album --album Artwork --enabled --confirm", true)
	for _, user := range users {
		a := call(user, "approve 101", true).Items[0]
		b := call(user, "approve 102", true).Items[0]
		if a.Files[0].Asset != b.Files[0].Asset || !b.Files[0].Verified {
			t.Fatal("duplicate after restore")
		}
		call(user, "disconnect immich", true)
		call(user, "disconnect x", true)
	}
	stop()
	t.Log("restored in a clean directory, rejected wrong key and old sessions, verified decisions, deduplication and disconnect")
}
