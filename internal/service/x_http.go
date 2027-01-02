package service

import (
	"bytes"
	"database/sql"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
)

func (s *Server) xHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != "127.0.0.1:18787" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.x
	if r.URL.Path == "/x/setup" && time.Now().Before(x.setupUntil) {
		if r.Method == "GET" {
			w.Header().Set("Referrer-Policy", "same-origin")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<!doctype html><title>Fizz · X setup</title><h1>Fizz local setup</h1><p>Enter only the native app’s public OAuth 2.0 client ID. No client secret is needed.</p><form method="post"><label>Public client ID <input type="password" autocomplete="off" name="client" required maxlength="180"></label><button>Save locally</button></form>`)
			return
		}
		if r.Method == "POST" && r.Header.Get("Origin") == origin {
			r.Body = http.MaxBytesReader(w, r.Body, 1024)
			id := strings.TrimSpace(r.PostFormValue("client"))
			if !clientFormat.MatchString(id) {
				http.Error(w, "Invalid public client ID", 400)
				return
			}
			_, e := s.db.Exec("INSERT INTO x_private(name,sealed) VALUES('client',?)", x.vault.Seal("client", "x-read-v1", id))
			x.setupUntil = time.Time{}
			if e != nil {
				http.Error(w, "Setup failed", 409)
				return
			}
			io.WriteString(w, "Public client ID saved. No authorization or API reads have occurred.")
			return
		}
	}
	if r.URL.Path == "/x/connected" && r.Method == "GET" {
		io.WriteString(w, "X authorization returned. Check x status in Fizz before syncing.")
		return
	}
	f := x.flow
	if r.Method != "GET" || f == nil || !time.Now().Before(f.until) {
		http.Error(w, "No active request. Start from Fizz.", 400)
		return
	}
	switch r.URL.Path {
	case "/x/start":
		if f.launch == "" || r.URL.Query().Get("request") != f.launch {
			http.Error(w, "Invalid authorization request", 400)
			return
		}
		f.launch = ""
		f.browser = token()
		http.SetCookie(w, &http.Cookie{Name: "fizz_oauth", Value: f.browser, Path: "/callback", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 300})
		http.Redirect(w, r, f.url, http.StatusSeeOther)
	case "/callback":
		cookie, e := r.Cookie("fizz_oauth")
		if e != nil || f.browser == "" || cookie.Value != f.browser || !f.client.Matches(r.URL.Query().Get("state")) {
			http.Error(w, "Invalid or expired login", 400)
			return
		}
		x.flow = nil
		http.SetCookie(w, &http.Cookie{Name: "fizz_oauth", Path: "/callback", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
		if r.URL.Query().Get("error") != "" || r.URL.Query().Get("code") == "" {
			http.Error(w, "X authorization canceled", 400)
			return
		}
		if e = s.finishX(f, r.URL.Query().Get("state"), r.URL.Query().Get("code")); e != nil {
			if e == contracts.ErrRate {
				http.Error(w, "X rate limited sign-in. Retry later.", 429)
				return
			}
			if e == contracts.ErrCredits {
				http.Error(w, e.Error(), 402)
				return
			}
			http.Error(w, "X sign-in failed. Check the account and permissions, then reconnect.", 400)
			return
		}
		http.Redirect(w, r, "/x/connected", http.StatusSeeOther)
	default:
		http.NotFound(w, r)
	}
}
func (s *Server) finishX(f *authorization, state, code string) error {
	tx, e := s.db.Begin()
	if e != nil {
		return internal
	}
	defer tx.Rollback()
	var current []byte
	if tx.QueryRow("SELECT session FROM users WHERE name=? AND expires>unixepoch() AND coalesce(json_extract(CAST(data AS TEXT),'$.Paused'),0)=0", f.user).Scan(&current) != nil || !bytes.Equal(current, f.session) {
		return contracts.ErrAuth
	}
	return s.saveGrant(tx, f.user, f.client, state, code, 0)
}

// Record the attempt even when it fails. Only a verified owner replaces a grant.
func (s *Server) saveGrant(tx *sql.Tx, user string, client *contracts.X, state, code string, budget int) error {
	var record xRecord
	if e := s.x.read(tx, user, &record); e != nil && e != sql.ErrNoRows {
		return internal
	}
	record.Budget.rollover(time.Now())
	if record.Budget.ReservedCents >= max(budget, record.monthly()) {
		return exhausted
	}
	if time.Now().Before(record.RetryAt) {
		return contracts.ErrRate
	}
	record.Budget.reserve("Authorization", 1, time.Now())
	client.Observe = record.Budget.observe
	client.Save = func(t contracts.Tokens) error {
		record.Owner = client.Owner
		record.Token = t
		return s.x.write(tx, user, &record)
	}
	if e := client.Callback(state, code); e != nil {
		record.RetryAt = client.RetryAt
		if s.x.write(tx, user, &record) != nil || tx.Commit() != nil {
			return internal
		}
		return e
	}
	return tx.Commit()
}
