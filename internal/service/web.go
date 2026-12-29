package service

import (
	"bytes"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	. "github.com/sweeneyngo/fizz/internal/domain"
)

//go:embed web/*
var uiFiles embed.FS

// One browser grant per Mac server. The public pairing code identifies a
// pending tab. It is never accepted as an authorization credential.
type browserAccess struct {
	pending, tab, session []byte
	code                  string
	pairUntil, expires    time.Time
	intent                *uiIntent
	thumbnails            bool
}
type uiIntent struct {
	command       Command
	owner, ticket string
	revision      []byte
	until         time.Time
}
type uiRequest struct {
	Month, ActualUSD                 string
	Op, Action, ID, Ticket, Revision string
	Label                            Label
	Nearby                           []string
}
type uiSnapshot struct {
	Missing, Recovered map[string]bool
	History            *HistoryReport
	Revisions          map[string]string
	Queued             map[string]bool
	Refreshed          time.Time
	Thumbnails         bool
	Reserved, Pages    int
	Expires            time.Time
}

func (s *Server) pairUI(w http.ResponseWriter, actor string, session []byte, code string, thumbs bool) {
	a := &s.browser
	if actor != "admin" || code == "" || a.code != code || !time.Now().Before(a.pairUntil) {
		http.Error(w, "Expired or unknown pairing request. Reload the local Fizz page.", http.StatusForbidden)
		return
	}
	*a = browserAccess{thumbnails: thumbs, session: session, tab: a.pending, expires: time.Now().Add(12 * time.Hour)}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{Message: "Paired this Fizz tab for up to 12 hours."})
}
func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	if r.Host != "127.0.0.1:18787" {
		http.NotFound(w, r)
		return
	}
	s.browserUI(w, r, r.URL.Path, origin, false, nil)
}

func (s *Server) browserUI(w http.ResponseWriter, r *http.Request, path, site string, hosted bool, owner *verifiedOwner) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src data:; img-src data: blob:; media-src blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Method == http.MethodGet {
		files := map[string]string{"/ui/": "index.html", "/ui/app.css": "app.css", "/ui/app.js": "app.js"}
		name, ok := files[path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		b, e := uiFiles.ReadFile("web/" + name)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		if name == "app.css" {
			fonts, err := uiFiles.ReadFile("web/fonts.css")
			if err != nil {
				http.Error(w, "Styles unavailable", http.StatusInternalServerError)
				return
			}
			b = append(b, fonts...)
		}
		if owner != nil && name == "index.html" {
			b = bytes.Replace(b, []byte("<html "), []byte("<html data-access "), 1)
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
		return
	}
	if r.Method != "POST" || path != "/ui/api" || r.Header.Get("Origin") != site || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "same-origin Fizz tab required", 403)
		return
	}
	var req uiRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid request", 400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := &s.browser
	now := time.Now()
	send := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	if owner != nil {
		a = owner.session(now)
		if a == nil {
			http.Error(w, "Sign in again.", 401)
			return
		}
	} else if req.Op == "pair" {
		key := token()
		a.pending = digest(key)
		a.code = token()[:10]
		a.pairUntil = now.Add(3 * time.Minute)
		send(map[string]any{"key": key, "code": a.code, "hosted": hosted})
		return
	}
	key := r.Header.Get("X-Fizz-Tab")
	if owner == nil && (len(key) != 64 || !bytes.Equal(a.tab, digest(key)) || !now.Before(a.expires)) {
		http.Error(w, "Pair this tab with Fizz.", 401)
		return
	}
	if req.Op == "lock" {
		*a = browserAccess{}
		send(true)
		return
	}
	tx, e := s.db.Begin()
	if e != nil {
		http.Error(w, "storage unavailable", 500)
		return
	}
	defer tx.Rollback()
	var authorized bool
	if !hosted && (tx.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE name='admin' AND session=? AND expires>?)", a.session, now.Unix()).Scan(&authorized) != nil || !authorized) {
		*a = browserAccess{}
		http.Error(w, "Mac session expired.", 401)
		return
	}
	var record xRecord
	if s.x.read(tx, "admin", &record) != nil || record.Owner == "" {
		http.Error(w, "Connect X in the Fizz CLI first.", 409)
		return
	}
	record.Budget.rollover(now)
	if req.Op == "usage" {
		report, err := record.Budget.report(req.Month)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		send(map[string]any{"report": report, "revision": hex.EncodeToString(usageVersion(report))})
		return
	}
	h, e := s.x.index(tx, "admin", &record)
	if e != nil {
		http.Error(w, "Cannot read history.", 500)
		return
	}
	ledger, e := s.x.ledger(&Account{Status: Status{User: "admin"}, tx: tx})
	if e != nil {
		http.Error(w, "Cannot read tracked copies.", 500)
		return
	}
	h.mergeCopies(ledger, record.Owner)
	switch req.Op {
	case "read":
		var out Response
		if h.report(Command{Value: "web-snapshot"}, &out) != nil {
			http.Error(w, "Cannot list history.", 500)
			return
		}
		available, err := savedKeys(tx)
		if err != nil {
			http.Error(w, "Couldn’t read saved details.", 500)
			return
		}
		missing := map[string]bool{}
		recovered := map[string]bool{}
		versions := map[string]string{}
		queued := map[string]bool{}
		for _, row := range out.History.Rows {
			if row.Key != "" && (!available[cardKey(record.Owner, row.Post)] || row.State == "attention" && row.Reason != "check-destination") {
				missing[row.ID] = true
				if a.thumbnails && available[recoveryKey(ledger[row.Post+"/"+row.Key], record.Owner, &row)] {
					recovered[row.ID] = true
				}
			}
			versions[row.ID] = hex.EncodeToString(h.uiRevision(&row))
			if !h.inactive(&row) && queueState(row.State) {
				queued[row.ID] = true
			}
		}
		// First use assigns random local IDs. Persist them before returning them to a tab.
		if h.newIDs {
			if s.x.write(tx, historyKey("admin", record.Owner), h) != nil || tx.Commit() != nil {
				http.Error(w, "Cannot initialize history.", 500)
				return
			}
		}
		if record.Day != now.UTC().Format(time.DateOnly) {
			record.Pages = 0
		}
		send(uiSnapshot{Missing: missing, Recovered: recovered, History: out.History, Revisions: versions, Queued: queued, Refreshed: h.Refreshed, Thumbnails: a.thumbnails && h.Current != nil, Reserved: record.Budget.ReservedCents, Pages: record.Pages, Expires: a.expires})
	case "hydrate":
		if !a.thumbnails || h.Current == nil {
			http.Error(w, "Refresh links and enable thumbnails first.", 403)
			return
		}
		s.queueDetails(w, tx, h, record.Owner, ledger, req)
	case "thumbnail":
		if !a.thumbnails {
			http.Error(w, "Thumbnails disabled.", 403)
			return
		}
		if h.Current == nil {
			http.Error(w, "Refresh current links before loading thumbnails.", 409)
			return
		}
		s.webMedia(w, tx, h, ledger, record.Owner, req.ID, true)
	case "detail":
		var out Response
		if h.report(Command{Value: "detail", ID: req.ID}, &out) != nil {
			http.Error(w, "Unknown entry.", 404)
			return
		}
		send(out.History.Rows[0])
	case "prepare":
		cmd, err := uiCommand(req, h)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		version := h.uiRevision(h.find(cmd.ID))
		if cmd.Value == "usage" {
			u, err := record.Budget.report(cmd.Month)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			version = usageVersion(u)
		}
		if hex.EncodeToString(version) != req.Revision {
			http.Error(w, "Saved data changed. Reload and review again.", 409)
			return
		}
		a.intent = &uiIntent{cmd, record.Owner, token(), version, now.Add(2 * time.Minute)}
		if record.Day != now.UTC().Format(time.DateOnly) {
			record.Pages = 0
		}
		send(map[string]any{"ticket": a.intent.ticket, "reserved": record.Budget.ReservedCents, "pages": record.Pages})
	case "confirm":
		intent := a.intent
		if intent == nil || req.Ticket != intent.ticket {
			http.Error(w, "Approval required.", 403)
			return
		}
		a.intent = nil
		cmd := intent.command
		current := h.uiRevision(h.find(cmd.ID))
		if cmd.Value == "usage" {
			u, _ := record.Budget.report(cmd.Month)
			current = usageVersion(u)
		}
		if !now.Before(intent.until) || intent.owner != record.Owner || !bytes.Equal(intent.revision, current) {
			http.Error(w, "This review changed or expired. Check it again.", 409)
			return
		}
		if cmd.Value == "preview" {
			s.webMedia(w, tx, h, ledger, record.Owner, cmd.ID, false)
			return
		}
		cmd.Confirm = true
		out, err := s.execute(tx, "admin", cmd)
		if errors.Is(err, internal) || tx.Commit() != nil {
			http.Error(w, "Could not save the outcome. Check history before retrying.", 500)
			return
		}
		if err != nil {
			http.Error(w, actionError(err, cmd.Value), 400)
			return
		}
		if out.Usage != nil {
			send(map[string]string{"message": "Saved X spend locally."})
			return
		}
		switch cmd.Value {
		case "skip":
			out.Message = "Skipped. You can reopen this item from History."
		case "reopen":
			out.Message = "Returned to the queue."
		case "recent":
			out.Message = "Checked recent likes and bookmarks. Use a full refresh to check for removals."
		case "refresh":
			out.Message = "Updated your likes and bookmarks."
		case "inspect":
			out.Message = "Checked the post for attachments."
		}
		send(map[string]string{"message": out.Message})
	default:
		http.Error(w, "Unsupported operation.", 400)
	}
}

func (h *historyIndex) uiRevision(row *HistoryRow) []byte {
	if row == nil {
		return nil
	}
	copy := *row
	copy.Events = nil
	copy.CurrentSources = h.currentSources(row)
	b, _ := json.Marshal(copy)
	return digest(string(b) + "/" + h.Digests[row.ID])
}

// No browser input is decoded into a CLI command. A single-use approval
// binds one row, operation and optional manual classification.
func uiCommand(req uiRequest, h *historyIndex) (Command, error) {
	cmd := Command{Op: "x", Value: req.Action, ID: req.ID, BudgetCents: 1000, DayLimit: 500}
	invalid := errors.New("Choose a current entry and an available action.")
	if req.Action == "usage" && req.ID == "" && req.Month != "" && req.Label == "" {
		if _, err := parseUSD(req.ActualUSD); err != nil {
			return Command{}, err
		}
		return Command{Op: "x", Value: "usage", Month: req.Month, ActualUSD: req.ActualUSD}, nil
	}
	if (req.Action == "refresh" || req.Action == "full") && req.ID == "" && req.Label == "" {
		cmd.Value = "refresh"
		if req.Action == "refresh" && h.Current != nil {
			cmd.Value = "recent"
		}
		return cmd, nil
	}
	row := h.find(req.ID)
	if row == nil || h.inactive(row) || req.Action != "resolve" && req.Label != "" {
		return Command{}, invalid
	}
	switch req.Action {
	case "preview":
		if canPreview(row) {
			return cmd, nil
		}
	case "inspect":
		if row.State == "indexed" {
			return cmd, nil
		}
	case "skip":
		if row.Destination == "" && queueState(row.State) && row.State != "attention" {
			return cmd, nil
		}
	case "reopen":
		if row.State == "skipped" {
			return cmd, nil
		}
	case "assess", "import":
		if row.Key != "" && (row.State == "pending" || row.State == "ready") {
			return cmd, nil
		}
	case "resolve":
		if canLabel(row) && req.Label.Confirmed() {
			cmd.Label = req.Label
			return cmd, nil
		}
	case "retry":
		if row.State == "failed" || row.State == "attention" && row.Reason == "check-destination" {
			return cmd, nil
		}
	}
	return Command{}, invalid
}

func usageVersion(report *XUsage) []byte {
	b, _ := json.Marshal(report)
	return digest(string(b))
}
