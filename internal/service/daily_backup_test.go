package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDailyOwnerRetention(t *testing.T) {
	root := t.TempDir()
	db, key := testOwnerDB(t, root)
	recovery := filepath.Join(root, "archive.key")
	if CreateKey(recovery) != nil {
		t.Fatal("recovery key")
	}
	backups := filepath.Join(root, "backups")
	if os.Mkdir(backups, 0700) != nil {
		t.Fatal("backup directory")
	}
	day := time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC)
	run := func(d time.Time, secret string) error {
		_, err := dailyOwner(db, secret, recovery, backups, d)
		return err
	}
	for i := 31; i > 0; i-- {
		if i == 18 {
			continue
		} // A missed day should not cost a restore point.
		if err := run(day.AddDate(0, 0, -i), key); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(backups, "daily")
	first := filepath.Join(dir, "2026-11-30.fizz")
	protected := []string{filepath.Join(backups, "owner-20251130T031500Z.fizz"), filepath.Join(dir, "notes.fizz"), filepath.Join(dir, "2025-02-31.fizz"), filepath.Join(dir, "2025-12-30.fizz.partial")}
	for _, file := range protected {
		if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(dir, "2025-11-20.fizz")
	if err := os.Symlink(protected[0], link); err != nil {
		t.Fatal(err)
	}
	today := filepath.Join(dir, "2026-12-31.fizz")
	if run(day, recovery) == nil {
		t.Fatal("bad server key accepted")
	}
	t.Run("restore failure", func(t *testing.T) {
		t.Setenv("TMPDIR", filepath.Join(root, "missing"))
		if run(day, key) == nil {
			t.Fatal("verification continued without scratch space")
		}
	})
	if _, err := os.Stat(first); err != nil {
		t.Fatal("pruned after failed export or verification")
	}
	if _, err := os.Stat(today); !os.IsNotExist(err) {
		t.Fatal("published failed snapshot")
	}
	if err := run(day, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("oldest daily archive retained")
	}
	for _, file := range append(protected, link, filepath.Join(dir, "2026-12-01.fizz")) {
		if _, err := os.Lstat(file); err != nil {
			t.Fatal("removed protected file", file)
		}
	}
	initial, err := os.Stat(today)
	if err != nil || initial.Mode().Perm() != 0600 {
		t.Fatal("private archive missing")
	}
	if err := run(day.Add(time.Hour), key); err != nil {
		t.Fatal(err)
	}
	again, err := os.Stat(today)
	if err != nil || !os.SameFile(initial, again) {
		t.Fatal("second run replaced archive")
	}
	if _, err := RestoreOwner(today, recovery, key, filepath.Join(root, "verify.db")); err != nil {
		t.Fatal(err)
	}
}
