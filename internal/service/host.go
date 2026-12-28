package service

import (
	"errors"
	"github.com/sweeneyngo/fizz/internal/providers"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// OwnerHost deliberately has no generic Server routes or background workers.
type OwnerHost struct {
	access             *accessGate
	server             *Server
	origin, base, host string
}

func OpenOwner(path, keyPath, publicURL string) (*OwnerHost, error) {
	u, err := url.Parse(publicURL)
	// Only the fixed SSH loopback endpoint can opt out of HTTPS.
	if err != nil || (u.Scheme != "https" && publicURL != "http://127.0.0.1:18788/fizz/") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || u.ForceQuery || (u.Path != "" && u.Path != "/" && u.Path != "/fizz" && u.Path != "/fizz/") {
		return nil, errors.New("expected HTTPS origin or the exact SSH loopback URL")
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("private restored database required")
	}
	key, e := readPrivate(keyPath)
	if e != nil {
		return nil, e
	}
	s, e := Open(path, false)
	if e != nil {
		return nil, e
	}
	var binding string
	if s.db.QueryRow("SELECT binding FROM destination WHERE id=1").Scan(&binding) != nil || binding != "owner-v1" || s.EnableX(key) != nil || s.EnablePersonal(key) != nil {
		s.Close()
		return nil, invalidBackup
	}
	tx, e := s.db.Begin()
	if e != nil {
		s.Close()
		return nil, e
	}
	_, e = snapshot(tx, s.x.vault)
	tx.Rollback()
	if e != nil {
		s.Close()
		return nil, e
	}
	return &OwnerHost{server: s, origin: u.Scheme + "://" + u.Host, base: strings.TrimSuffix(u.Path, "/") + "/", host: u.Host}, nil
}
func (h *OwnerHost) Close() error { return h.server.Close() }

func (h *OwnerHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Host != h.host || r.URL.RawPath != "" || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	var owner *verifiedOwner
	if h.access != nil {
		owner = h.access.verify(r)
		if owner == nil {
			http.Error(w, "Sign in to Fizz.", http.StatusUnauthorized)
			return
		}
	}
	if r.Method == "GET" && r.URL.Path == strings.TrimSuffix(h.base, "/") {
		http.Redirect(w, r, h.base, http.StatusPermanentRedirect)
		return
	}
	rel, ok := strings.CutPrefix(r.URL.Path, h.base)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// Only these relative assets and one same-origin API exist on this listener.
	switch rel {
	case "", "app.js", "app.css", "api":
	default:
		http.NotFound(w, r)
		return
	}
	h.server.browserUI(w, r, "/ui/"+rel, h.origin, true, owner)
}

// Pair is only called from a private, local Unix socket.
func (h *OwnerHost) Pair(code string, thumbs bool) bool {
	if h.access != nil {
		return false
	}
	s := h.server
	s.mu.Lock()
	defer s.mu.Unlock()
	a := &s.browser
	if code == "" || code != a.code || !time.Now().Before(a.pairUntil) {
		return false
	}
	*a = browserAccess{tab: a.pending, thumbnails: thumbs, expires: time.Now().Add(12 * time.Hour)}
	return true
}

func (h *OwnerHost) UseClassifier(c providers.Classifier) { h.server.UseClassifier(c) }
