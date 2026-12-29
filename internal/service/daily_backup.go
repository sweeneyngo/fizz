package service

import (
	"os"
	"path/filepath"
	"time"
)

const dailyKeep = 30

// DailyOwner runs only in the offline backup container. The online host
// never needs access to the recovery key or archive directory.
func DailyOwner(db, key, recovery, backups string) (BackupInfo, error) {
	return dailyOwner(db, key, recovery, backups, time.Now().UTC())
}

func dailyOwner(db, key, recovery, backups string, day time.Time) (BackupInfo, error) {
	var empty BackupInfo
	dir := filepath.Join(backups, "daily")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return empty, err
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return empty, invalidBackup
	}
	name := day.UTC().Format(time.DateOnly) + ".fizz"
	final := filepath.Join(dir, name)
	// Stage on the same filesystem. Only a verified archive can acquire the
	// dated filename. A rerun rechecks an existing archive without replacing it.
	source := final
	var expected BackupInfo
	if _, err := os.Lstat(final); os.IsNotExist(err) {
		stage, err := os.MkdirTemp(dir, ".pending-")
		if err != nil {
			return empty, err
		}
		defer os.Remove(stage)
		source = filepath.Join(stage, "snapshot")
		defer os.Remove(source)
		expected, err = BackupOwner(db, key, recovery, source)
		if err != nil {
			return empty, err
		}
	} else if err != nil {
		return empty, err
	}

	restored, err := verifyDaily(source, recovery)
	if err != nil {
		return empty, err
	}
	if source != final {
		if restored != expected {
			return empty, invalidBackup
		}
		if err := os.Link(source, final); err != nil {
			return empty, err
		}
	}
	// Persist the new directory entry before removing any older snapshot.
	folder, err := os.Open(dir)
	if err != nil {
		return empty, err
	}
	defer folder.Close()
	if err := folder.Sync(); err != nil {
		return empty, err
	}
	return restored, pruneDaily(dir, name)
}

func verifyDaily(archive, recovery string) (BackupInfo, error) {
	tmp, err := os.MkdirTemp("", "fizz-check-")
	if err != nil {
		return BackupInfo{}, err
	}
	defer os.RemoveAll(tmp)
	key := filepath.Join(tmp, "check.key")
	if err := CreateKey(key); err != nil {
		return BackupInfo{}, err
	}
	return RestoreOwner(archive, recovery, key, filepath.Join(tmp, "check.db"))
}

func pruneDaily(dir, today string) error {
	// ReadDir sorts ISO dates oldest first. Never count future dates, links,
	// staging files or manual backups towards the retention limit.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var older []string
	for _, entry := range entries {
		name := entry.Name()
		if name >= today || !entry.Type().IsRegular() {
			continue
		}
		if _, err := time.Parse(time.DateOnly+".fizz", name); err == nil {
			older = append(older, name)
		}
	}
	for len(older) >= dailyKeep {
		if err := os.Remove(filepath.Join(dir, older[0])); err != nil {
			return err
		}
		older = older[1:]
	}
	return nil
}
