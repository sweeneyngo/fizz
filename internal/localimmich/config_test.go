package localimmich

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateConfig(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "key")
	store, c, e := Open(dir, key, true)
	if e != nil {
		t.Fatal(e)
	}
	c.Users["admin"].Key = "test-scoped-credential"
	if e = store.Save(c); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(store.path)
	if e != nil || bytes.Contains(raw, []byte(c.Users["admin"].Key)) || bytes.Contains(raw, []byte(c.Users["member"].Password)) {
		t.Fatal("plaintext credentials")
	}
	_, loaded, e := Open(dir, key, false)
	if e != nil || loaded.Users["admin"].Key != c.Users["admin"].Key {
		t.Fatal("could not read config")
	}
	if e = os.Chmod(key, 0644); e != nil {
		t.Fatal(e)
	}
	if _, _, e = Open(dir, key, false); e == nil {
		t.Fatal("insecure key mode accepted")
	}
}
