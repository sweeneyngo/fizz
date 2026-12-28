package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

func testOwnerDB(t *testing.T, dir string) (string, string) {
	t.Helper()
	path, key := filepath.Join(dir, "owner.db"), filepath.Join(dir, "server.key")
	if CreateKey(key) != nil {
		t.Fatal("key")
	}
	v, e := vaultAt(key)
	if e != nil {
		t.Fatal(e)
	}
	h := historyIndex{Seeded: true, Rows: map[string]*HistoryRow{}, Current: map[string]string{"1": "likes"}}
	h.discover("likes", []string{"1"})
	h.newIDs = false // mirror the persisted history snapshot
	a := ownerArchive{Created: time.Now(), Client: "fixture", X: xRecord{Owner: "123"}, History: h, Copies: copyLedger{}, Personal: personalRecord{LibraryOnly: true, Connection: contracts.Personal{Origin: "https://test.invalid", Owner: "owner", Key: "mock"}}}
	if e = restoreDB(path, a, v); e != nil {
		t.Fatal(e)
	}
	if os.Chmod(path, 0600) != nil {
		t.Fatal("private db")
	}
	return path, key
}

func TestHostedOwner(t *testing.T) {
	path, key := testOwnerDB(t, t.TempDir())
	const site = "https://example.invalid"
	if _, err := OpenOwner(path, key, "http://example.invalid"); err == nil {
		t.Fatal("accepted plaintext")
	}
	for _, prefix := range []string{"/fizz/", "/"} {
		h, e := OpenOwner(path, key, site+prefix)
		if e != nil {
			t.Fatal(e)
		}
		request := func(method, url, origin, tab, body string, want int) *httptest.ResponseRecorder {
			t.Helper()
			r := httptest.NewRequest(method, url, bytes.NewBufferString(body))
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Fizz-Tab", tab)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
				t.Fatalf("%s got %d expected %d", url, w.Code, want)
			}
			return w
		}
		base := site + prefix
		for _, p := range []string{"", "app.css", "app.js"} {
			request("GET", base+p, "", "", "", 200)
		}
		for _, p := range []string{"command", "callback", "x/setup", "login", "import", "healthz", "ui/api", "../command"} {
			request("POST", base+p, site, "", "", 404)
		}
		request("GET", "https://other.invalid"+prefix, "", "", "", 404)
		api := base + "api"
		request("POST", api, "https://other.invalid", "", "{}", 403)
		w := request("POST", api, site, "", `{"Op":"pair"}`, 200)
		var pair struct {
			Key, Code string
			Hosted    bool
		}
		if json.Unmarshal(w.Body.Bytes(), &pair) != nil || !pair.Hosted || len(pair.Key) != 64 {
			t.Fatal("bad pair")
		}
		request("POST", api, site, pair.Key, `{"Op":"read"}`, 401)
		if h.Pair("bad", false) || !h.Pair(pair.Code, false) || h.Pair(pair.Code, false) {
			t.Fatal("pair reuse")
		}
		request("POST", api, site, pair.Code, `{"Op":"read"}`, 401)
		request("POST", api, site, pair.Key, `{"Op":"read"}`, 200)
		request("POST", api, site, pair.Key, `{"Op":"prepare","Action":"schedule"}`, 400)
		request("POST", api, site, pair.Key, `{"Op":"confirm"}`, 403)
		request("POST", api, site, pair.Key, `{"Op":"lock"}`, 200)
		request("POST", api, site, pair.Key, `{"Op":"read"}`, 401)
		h.Close()
	}
}
