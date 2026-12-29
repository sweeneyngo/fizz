package service

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

func TestOwnerRecovery(t *testing.T) {
	dir := t.TempDir()
	src, key, backup, recovery, dst, next := dir+"/live.db", dir+"/server.key", dir+"/archive", dir+"/recovery.key", dir+"/new.db", dir+"/next.key"
	for _, k := range []string{key, recovery, next} {
		if CreateKey(k) != nil {
			t.Fatal("key")
		}
	}
	s, err := Open(src, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	secret, _ := os.ReadFile(key)
	if s.EnableX(secret) != nil || s.EnablePersonal(secret) != nil {
		t.Fatal("vault")
	}
	u := newAccount("admin")
	u.Paused = true
	u.PersonalSeal = s.personalVault.Seal("admin", personalPurpose, personalRecord{LibraryOnly: true, Tagging: true, Connection: contracts.Personal{Origin: "https://example.invalid", Owner: "one", Key: "test-key"}})
	data, _ := json.Marshal(u)
	tx, _ := s.db.Begin()
	if _, err = tx.Exec("INSERT INTO users(name,session,invite,data) VALUES('admin',?,?,?)", digest("a"), digest("b"), data); err != nil {
		t.Fatal(err)
	}
	tx.Exec("INSERT INTO staged VALUES('admin','discard','test')")
	r := xRecord{Owner: "one", IDs: map[string][]string{"likes": {"42"}}, Token: contracts.Tokens{Access: "test-access"}}
	r.Budget.reserve("Thumbnails", 3, time.Now())
	h, _ := s.x.index(tx, "admin", &r)
	for k, v := range map[string]any{"client": "client", "admin": r, "media:admin": copyLedger{}, historyKey("admin", "one"): h} {
		if s.x.write(tx, k, v) != nil {
			t.Fatal("seed")
		}
	}
	if tx.Commit() != nil {
		t.Fatal("commit")
	}
	// A pre-card archive must remain restorable with the new binary.
	sourceVault, _ := vaultAt(key)
	archiveVault, _ := vaultAt(recovery)
	tx, _ = s.db.Begin()
	old, e := snapshot(tx, sourceVault)
	tx.Rollback()
	if e != nil || saveNew(dir+"/legacy", archiveVault.Seal("admin", legacyArchivePurpose, old)) != nil {
		t.Fatal("legacy archive")
	}
	if info, e := RestoreOwner(dir+"/legacy", recovery, next, dir+"/legacy.db"); e != nil || info.Entries != 1 || info.Posts != 0 {
		t.Fatal("legacy restore", e)
	}
	before, e := BackupOwner(src, key, recovery, backup)
	if e != nil || before.Entries != 1 {
		t.Fatal(e)
	}
	if _, err = BackupOwner(src, key, recovery, backup); err == nil {
		t.Fatal("overwrite archive")
	}
	if _, err = RestoreOwner(backup, key, next, dst); err == nil {
		t.Fatal("wrong recovery key")
	}
	b, _ := os.ReadFile(backup)
	if bytes.Contains(b, []byte("test-access")) || bytes.Contains(b, []byte("test-key")) {
		t.Fatal("cleartext")
	}
	b[len(b)-1] ^= 1
	bad := filepath.Join(dir, "corrupt")
	os.WriteFile(bad, b, 0600)
	if _, err = RestoreOwner(bad, recovery, next, dst); err == nil {
		t.Fatal("tampering")
	}
	after, e := RestoreOwner(backup, recovery, next, dst)
	if e != nil || before != after {
		t.Fatal(e)
	}
	if _, err = RestoreOwner(backup, recovery, next, dst); err == nil {
		t.Fatal("overwrite database")
	}
	restored, e := Open(dst, false)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	tx, _ = restored.db.Begin()
	defer tx.Rollback()
	var count int
	if tx.QueryRow("SELECT (SELECT count(*) FROM staged)+(SELECT count(*) FROM users WHERE session IS NOT NULL OR invite IS NOT NULL)").Scan(&count) != nil || count != 0 {
		t.Fatal("unexpected state")
	}
	wrong, _ := vaultAt(key)
	if _, e = snapshot(tx, wrong); e == nil {
		t.Fatal("old key works")
	}
	v, _ := vaultAt(next)
	a, e := snapshot(tx, v)
	if e != nil || !a.Paused || a.X.Budget.ReservedCents != 3 || a.X.Daily != nil || a.X.Token.Access != "test-access" || a.Personal.Connection.Key != "test-key" {
		t.Fatal("lost owner state")
	}
}
