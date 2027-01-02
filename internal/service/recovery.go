package service

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

const legacyArchivePurpose = "fizz-owner-archive-v1"
const archivePurpose = "fizz-owner-archive-v2"

var invalidBackup = errors.New("invalid owner backup, key or source state")

// Deliberately exclude login grants, test tenants, staged uploads and jobs.
type ownerArchive struct {
	Created  time.Time
	Client   string
	X        xRecord
	Personal personalRecord
	History  historyIndex
	Copies   copyLedger
	Paused   bool
	Cards    cardArchive
}

type BackupInfo struct {
	Created                        time.Time
	Entries, Copies, ReservedCents int
	Posts, Thumbnails, Recovered   int
}

func (a *ownerArchive) info() BackupInfo {
	return BackupInfo{
		Created: a.Created, Entries: len(a.History.Rows), Copies: len(a.Copies), ReservedCents: a.X.Budget.ReservedCents,
		Posts: len(a.Cards.Posts), Thumbnails: len(a.Cards.Posters), Recovered: len(a.Cards.Recovered),
	}
}

func (a *ownerArchive) valid() bool {
	p := a.Personal.Connection
	if a.Created.IsZero() || a.X.Daily != nil || a.X.Owner == "" || a.Client == "" || !a.Personal.LibraryOnly || p.Owner == "" || p.Key == "" || !a.History.Seeded || a.History.Rows == nil {
		return false
	}
	for _, copy := range a.Copies {
		if copy == nil || copy.XOwner != a.X.Owner || copy.Owner != p.Owner || copy.Origin != p.Origin || !copy.Direct {
			return false
		}
	}
	return true
}

func snapshot(tx *sql.Tx, v contracts.Vault) (ownerArchive, error) {
	a := ownerArchive{Created: time.Now().UTC()}
	x := liveX{vault: v}
	var data []byte
	var u Account
	if tx.QueryRow("SELECT data FROM users WHERE name='admin'").Scan(&data) != nil || json.Unmarshal(data, &u) != nil || u.User != "admin" || !u.Admin ||
		v.Decode("admin", personalPurpose, u.PersonalSeal, &a.Personal) != nil ||
		x.read(tx, "client", &a.Client) != nil || x.read(tx, "admin", &a.X) != nil ||
		x.read(tx, historyKey("admin", a.X.Owner), &a.History) != nil ||
		x.read(tx, "media:admin", &a.Copies) != nil || !a.valid() {
		return ownerArchive{}, invalidBackup
	}
	a.Paused = u.Paused
	return a, nil
}

func readPrivate(path string) ([]byte, error) {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("private file required")
	}
	return os.ReadFile(path)
}

func saveNew(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	if e != nil {
		os.Remove(path)
	}
	return e
}

func CreateKey(path string) error {
	key := make([]byte, 32)
	rand.Read(key)
	return saveNew(path, key)
}

func vaultAt(path string) (contracts.Vault, error) {
	key, e := readPrivate(path)
	if e != nil {
		return contracts.Vault{}, e
	}
	return contracts.NewVault(key)
}

// Read all records in the same read-only SQLite transaction, including WAL data.
func BackupOwner(dbPath, keyPath, recoveryPath, out string) (BackupInfo, error) {
	var empty BackupInfo
	v, e := vaultAt(keyPath)
	if e != nil {
		return empty, e
	}
	recovery, e := vaultAt(recoveryPath)
	if e != nil {
		return empty, e
	}
	path, e := filepath.Abs(dbPath)
	if e != nil {
		return empty, e
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&" + waitForLock}
	db, e := sql.Open("sqlite", uri.String())
	if e != nil {
		return empty, e
	}
	defer db.Close()
	tx, e := db.Begin()
	if e != nil {
		return empty, e
	}
	defer tx.Rollback()
	a, e := snapshot(tx, v)
	if e != nil {
		return empty, e
	}
	if e = a.readCards(tx, v); e != nil {
		return empty, e
	}
	tx.Rollback()
	sealed := recovery.Seal("admin", archivePurpose, a)
	var verified ownerArchive
	if recovery.Decode("admin", archivePurpose, sealed, &verified) != nil || !verified.valid() || !reflect.DeepEqual(verified.Cards, a.Cards) {
		return empty, invalidBackup
	}
	return a.info(), saveNew(out, sealed)
}

// Restore only to a new database. The destination uses its own encryption key.
func RestoreOwner(archive, recoveryPath, keyPath, dbPath string) (BackupInfo, error) {
	var empty BackupInfo
	v, e := vaultAt(keyPath)
	if e != nil {
		return empty, e
	}
	recovery, e := vaultAt(recoveryPath)
	if e != nil {
		return empty, e
	}
	sealed, e := readPrivate(archive)
	if e != nil {
		return empty, e
	}
	var a ownerArchive
	// Older archives have no cards. A new purpose stops older tools from
	// silently discarding the cards in a new backup.
	if recovery.Decode("admin", archivePurpose, sealed, &a) != nil {
		if recovery.Decode("admin", legacyArchivePurpose, sealed, &a) != nil {
			return empty, invalidBackup
		}
	}
	if !a.valid() {
		return empty, invalidBackup
	}
	f, e := os.CreateTemp(filepath.Dir(dbPath), ".restore-*.db")
	if e != nil {
		return empty, e
	}
	defer os.Remove(f.Name())
	if e = f.Close(); e != nil {
		return empty, e
	}
	if e = restoreDB(f.Name(), a, v); e != nil {
		return empty, e
	}
	return a.info(), os.Link(f.Name(), dbPath)
}

func restoreDB(path string, a ownerArchive, v contracts.Vault) error {
	s, e := Open(path, false)
	if e != nil {
		return e
	}
	defer s.Close()
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("CREATE TABLE x_private(name TEXT PRIMARY KEY,sealed BLOB NOT NULL); CREATE TABLE destination(id INTEGER PRIMARY KEY CHECK(id=1),binding TEXT NOT NULL); INSERT INTO destination VALUES(1,'owner-v1')"); e != nil {
		return e
	}
	u := newAccount("admin")
	u.Paused = a.Paused
	u.PersonalSeal = v.Seal("admin", personalPurpose, a.Personal)
	data, e := json.Marshal(u)
	if e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO users(name,data) VALUES('admin',?)", data); e != nil {
		return e
	}
	x := liveX{vault: v}
	for name, value := range map[string]any{"client": a.Client, "admin": a.X, historyKey("admin", a.X.Owner): a.History, "media:admin": a.Copies} {
		if x.write(tx, name, value) != nil {
			return invalidBackup
		}
	}
	if e = a.writeCards(tx, &x); e != nil {
		return e
	}
	check, e := snapshot(tx, v)
	check.Created = a.Created
	if e != nil || check.readCards(tx, v) != nil || !reflect.DeepEqual(check, a) {
		return invalidBackup
	}
	return tx.Commit()
}
