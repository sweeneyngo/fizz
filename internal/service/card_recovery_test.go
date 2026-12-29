package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

func TestOfflineCardRecovery(t *testing.T) {
	s, _ := previewFixture(t, nil)
	saveFixturePost(t, s)
	dir := t.TempDir()
	key, recovery, next, archive, dst := dir+"/key", dir+"/recovery", dir+"/next", dir+"/backup", dir+"/new.db"
	var src string
	if s.db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&src) != nil || os.WriteFile(key, make([]byte, 32), 0600) != nil || CreateKey(recovery) != nil || CreateKey(next) != nil {
		t.Fatal("fixture keys")
	}
	u := newAccount("admin")
	u.PersonalSeal = s.x.vault.Seal("admin", personalPurpose, personalRecord{LibraryOnly: true, Connection: contracts.Personal{Origin: "https://test.invalid", Key: "mock", Owner: "one"}})
	data, _ := json.Marshal(u)
	tx, _ := s.db.Begin()
	v := &xCopy{Direct: true, Verified: true, XOwner: "11", Post: "2", Key: "7_2", Author: "4", Owner: "one", Origin: "https://test.invalid", Asset: "asset", Checksum: "sum", Label: "SFW"}
	var h historyIndex
	if s.x.read(tx, historyKey("admin", "11"), &h) != nil {
		t.Fatal("history")
	}
	ledger := copyLedger{"2/7_2": v}
	h.mergeCopies(ledger, "11")
	legacy := recoveredCard{Image: picture(90), Name: "Local creator", Handle: "localonly"}
	if _, e := tx.Exec("UPDATE users SET data=? WHERE name='admin'", data); e != nil || s.x.write(tx, "media:admin", ledger) != nil || s.x.write(tx, recoveryKey(v, "11", h.row("2", "7_2")), legacy) != nil {
		t.Fatal("seed")
	}
	p, e := s.x.savedPost(tx, "11", "1")
	if e != nil {
		t.Fatal(e)
	}
	other := cardKey("other", "1")
	original := mediaKey("11", "1", "7_2", false)
	if s.x.write(tx, other, p.Snapshot()) != nil || s.x.storeMedia(tx, original, []byte("original")) != nil {
		t.Fatal("exclusion fixture")
	}
	photo, e := s.x.savedMedia(tx, "11", "1", p.Files[0], true)
	if e != nil || tx.Commit() != nil {
		t.Fatal("mock thumbnail")
	}
	deny := xTransport(func(*http.Request) (int, string) { t.Fatal("network used"); return 500, "" })
	s.x.transport = deny
	before, e := BackupOwner(src, key, recovery, archive)
	if e != nil {
		t.Fatal(e)
	}
	if before.Posts != 1 || before.Thumbnails != 1 || before.Recovered != 1 {
		t.Fatal("wrong backup counts")
	}
	raw, e := os.ReadFile(archive)
	if e != nil || bytes.Contains(raw, []byte("Hello world")) || bytes.Contains(raw, []byte("localonly")) || bytes.Contains(raw, photo) {
		t.Fatal("archive privacy")
	}
	recoveryVault, _ := vaultAt(recovery)
	var wrongVersion ownerArchive
	if recoveryVault.Decode("admin", legacyArchivePurpose, raw, &wrongVersion) == nil {
		t.Fatal("legacy tool could silently drop cards")
	}
	after, e := RestoreOwner(archive, recovery, next, dst)
	if e != nil || before != after {
		t.Fatal("restore", e)
	}
	restored, e := Open(dst, false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	secret, _ := os.ReadFile(next)
	if restored.EnableX(secret) != nil {
		t.Fatal("key")
	}
	var excluded int
	if restored.db.QueryRow("SELECT count(*) FROM x_private WHERE name IN (?,?)", other, original).Scan(&excluded) != nil || excluded != 0 {
		t.Fatal("copied other owner or original")
	}
	restored.x.transport = deny
	restored.personalTransport = deny
	b := pairWithPosters(t, restored, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	if len(snap.Missing) != 1 || !snap.Recovered[h.row("2", "7_2").ID] {
		t.Fatal("restore lost saved or recovered cards")
	}
	for _, c := range []struct {
		post, name, handle, caption string
		image                       []byte
	}{
		{"1", "Kai+%26+Jo", "kaijo", "Hello+world", photo},
		{"2", "Local+creator", "localonly", "", legacy.Image},
	} {
		w := b.send(uiRequest{Op: "thumbnail", ID: h.row(c.post, "7_2").ID}, 200, nil)
		if !bytes.Equal(w.Body.Bytes(), c.image) || w.Header().Get("X-Fizz-Name") != c.name || w.Header().Get("X-Fizz-Handle") != c.handle || w.Header().Get("X-Fizz-Text") != c.caption {
			t.Fatal("changed card", c.post)
		}
	}

	// Damage a present thumbnail. Only genuinely absent thumbnails may be skipped.
	if _, e := s.db.Exec("UPDATE x_private SET sealed=zeroblob(length(sealed)) WHERE name=?", mediaKey("11", "1", "7_2", true)); e != nil {
		t.Fatal(e)
	}
	if _, e := BackupOwner(src, key, recovery, dir+"/damaged"); e == nil {
		t.Fatal("damaged thumbnail accepted")
	}
}
