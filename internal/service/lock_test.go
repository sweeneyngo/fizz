package service

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// The daily backup reads the live database. Neither side may fail only because
// the other one holds the file for a moment.
func TestSaveAndBackupWait(t *testing.T) {
	dir := t.TempDir()
	path, key := testOwnerDB(t, dir)
	recovery := filepath.Join(dir, "recovery.key")
	if CreateKey(recovery) != nil {
		t.Fatal("key")
	}
	s, e := Open(path, false)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	other, e := sql.Open("sqlite", path)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	ctx := context.Background()
	for _, tc := range []struct {
		name, lock string
		run        func() error
	}{
		{"save during a backup", "BEGIN", func() error {
			_, e := s.db.Exec("UPDATE users SET expires=1")
			return e
		}},
		{"backup during a save", "BEGIN EXCLUSIVE", func() error {
			_, e := BackupOwner(path, key, recovery, filepath.Join(dir, "copy.fizz"))
			return e
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, e := other.Conn(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer c.Close()
			var users int
			if _, e = c.ExecContext(ctx, tc.lock); e != nil {
				t.Fatal(e)
			}
			if e = c.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&users); e != nil {
				t.Fatal(e)
			}
			released := make(chan error, 1)
			start := time.Now()
			time.AfterFunc(300*time.Millisecond, func() {
				_, e := c.ExecContext(ctx, "COMMIT")
				released <- e
			})
			e = tc.run()
			waited := time.Since(start)
			if r := <-released; r != nil || e != nil || waited < 250*time.Millisecond {
				t.Fatal("did not wait", e, r, waited)
			}
		})
	}
}
