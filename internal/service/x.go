package service

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

// Live X is isolated from every fixture job. Only an authenticated owner can
// request a page or opt into daily reads. No delegated access.
type liveX struct {
	candidates map[string]mediaCandidate
	vault      contracts.Vault
	transport  http.RoundTripper
	setupUntil time.Time
	flow       *authorization
}
type authorization struct {
	user                 string
	session              []byte
	until                time.Time
	launch, browser, url string
	client               *contracts.X
}
type budget struct {
	ResourceDay   string
	SeenResources map[string]bool
	Usage         map[string]*usageMonth
	Month         string
	ReservedCents int
}

const maxCents = 100
const pageCents = 6 // ten standard post reads plus one possible identity check
var exhausted = errors.New("local monthly X request budget exhausted")

func (b *budget) rollover(now time.Time) {
	month := now.UTC().Format("2006-01")
	b.initMonth()
	if b.Month != month {
		b.Month = month
		b.ReservedCents = 0
		b.initMonth()
	}
}

type xRecord struct {
	Daily            *dailyPlan
	Budget           budget
	Owner            string
	Token            contracts.Tokens
	IDs              map[string][]string
	Next             map[string]string
	Day              string
	Pages            int
	RetryAt, Updated time.Time
}

const pageLimit = 10
const origin = "http://127.0.0.1:18787"

var clientFormat = regexp.MustCompile("^[a-zA-Z0-9._=-]{15,180}$")
var notConnected = errors.New("connect X first")
var confirmUse = errors.New("confirm X use-case approval and existing spend limits with x connect --confirm")

func (s *Server) EnableX(key []byte) error {
	v, e := contracts.NewVault(key)
	if e != nil {
		return e
	}
	if _, e = s.db.Exec("CREATE TABLE IF NOT EXISTS x_private (name TEXT PRIMARY KEY, sealed BLOB NOT NULL)"); e != nil {
		return e
	}
	s.x = &liveX{vault: v, transport: &http.Transport{IdleConnTimeout: 30 * time.Second}}
	return nil
}
func (x *liveX) read(tx *sql.Tx, name string, target any) error {
	var b []byte
	if e := tx.QueryRow("SELECT sealed FROM x_private WHERE name=?", name).Scan(&b); e != nil {
		return e
	}
	return x.vault.Decode(name, "x-read-v1", b, target)
}
func (x *liveX) write(tx *sql.Tx, name string, data any) error {
	_, e := tx.Exec("INSERT OR REPLACE INTO x_private(name,sealed) VALUES(?,?)", name, x.vault.Seal(name, "x-read-v1", data))
	if e != nil {
		return internal
	}
	return nil
}
func (x *liveX) client(tx *sql.Tx, actor, id string, r *xRecord) *contracts.X {
	c := &contracts.X{Owner: r.Owner, ClientID: id, Client: contracts.Client{Transport: x.transport, RetryAt: r.RetryAt}}
	c.Restore(r.Token)
	c.Observe = r.Budget.observe
	c.Save = func(t contracts.Tokens) error {
		r.Owner = c.Owner
		r.Token = t
		return x.write(tx, actor, r)
	}
	return c
}
func (x *liveX) command(tx *sql.Tx, actor string, c Command) (Response, error) {
	var out Response
	if c.User != actor || c.All || c.DryRun || c.Source != "" && c.Source != "likes" && c.Source != "bookmarks" {
		return out, errors.New("X is owner-only. Choose likes or bookmarks")
	}
	var id string
	if e := x.read(tx, "client", &id); e != nil && e != sql.ErrNoRows {
		return out, internal
	}
	var r xRecord
	if e := x.read(tx, actor, &r); e != nil && e != sql.ErrNoRows {
		return out, internal
	}
	r.Budget.rollover(time.Now())
	today := time.Now().UTC().Format(time.DateOnly)
	if r.Day != today {
		r.Day = today
		r.Pages = 0
	}
	if r.IDs == nil {
		r.IDs = map[string][]string{}
		r.Next = map[string]string{}
	}
	report := func() {
		out.Live = &XReport{MonthlyLimit: r.monthly(), DailyLimit: r.daily(), Configured: id != "", Connected: r.Token.Access != "", Likes: len(r.IDs["likes"]), Bookmarks: len(r.IDs["bookmarks"]), MoreLikes: r.Next["likes"] != "", MoreBookmarks: r.Next["bookmarks"] != "", PagesToday: r.Pages, ReservedCents: r.Budget.ReservedCents, Updated: r.Updated}
	}
	switch c.Value {
	case "usage":
		return x.usage(tx, actor, &r, c)
	case "schedule":
		return x.configure(tx, actor, c, &r)
	case "setup":
		if actor != "admin" || id != "" {
			return out, errors.New("only the admin can initialize an unconfigured client")
		}
		x.setupUntil = time.Now().Add(3 * time.Minute)
		out.Message = "Open " + origin + "/x/setup on this Mac within three minutes."
		return out, nil
	case "status":
		report()
		return out, nil
	case "disconnect":
		if actor == "admin" {
			x.candidates = nil
		}
		if x.flow != nil && x.flow.user == actor {
			x.flow = nil
		}
		r = xRecord{Budget: r.Budget, Pages: r.Pages, Day: r.Day, RetryAt: r.RetryAt}
		out.Message = "Local X tokens and live window cleared. Encrypted history remains. Revoke app access in X settings to end the provider grant."
		return out, x.write(tx, actor, &r)
	case "list":
		report()
		links := map[string]*Item{}
		for _, source := range []string{"likes", "bookmarks"} {
			for _, post := range r.IDs[source] {
				if links[post] == nil {
					links[post] = &Item{ID: post, Owner: actor, URL: "https://x.com/i/web/status/" + post, Sources: map[string]bool{}, State: "link"}
				}
				links[post].Sources[source] = true
			}
		}
		for _, i := range links {
			if c.Source == "" || i.Sources[c.Source] {
				out.Items = append(out.Items, i)
			}
		}
		sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].ID > out.Items[j].ID })
		return out, nil
	case "connect", "sync", "more", "check-bookmarks":
	default:
		return out, errors.New("use x setup, connect, status, sync, more, list or disconnect")
	}
	if id == "" {
		return out, errors.New("initialize X with admin x setup")
	}
	var session []byte
	var paused bool
	if tx.QueryRow("SELECT session,coalesce(json_extract(CAST(data AS TEXT),'$.Paused'),0) FROM users WHERE name=?", actor).Scan(&session, &paused) != nil {
		return out, internal
	}
	if paused {
		return out, errors.New("account paused")
	}
	if time.Now().Before(r.RetryAt) {
		return out, contracts.ErrRate
	}
	if c.Value == "connect" {
		if r.Budget.ReservedCents >= r.monthly() {
			return out, exhausted
		}
		if !c.Confirm {
			return out, confirmUse
		}
		if x.flow != nil && time.Now().Before(x.flow.until) {
			return out, errors.New("authorization already pending, wait five minutes or disconnect")
		}
		api := x.client(tx, actor, id, &r)
		api.Save = nil // callback rebinds persistence to its own transaction
		f := &authorization{user: actor, session: session, until: time.Now().Add(5 * time.Minute), launch: token(), client: api, url: api.Begin()}
		x.flow = f
		out.Launch = origin + "/x/start?request=" + f.launch
		return out, nil
	}
	if r.Token.Access == "" {
		return out, notConnected
	}
	if c.Value == "check-bookmarks" {
		if actor != "admin" || !c.Confirm {
			return out, errors.New("admin must confirm diagnostic reads")
		}
		if r.Pages+2 > r.daily() {
			return out, dayFull
		}
		// Reserve for the maximum possible default page plus identity and refresh.
		if r.Budget.ReservedCents+52 > r.monthly() {
			return out, exhausted
		}
		r.Pages += 2
		r.Budget.reserve("Bookmark diagnostic", 52, time.Now())
		api := x.client(tx, actor, id, &r)
		ids, next, err := api.CheckBookmarks()
		r.RetryAt = api.RetryAt
		if errors.Is(err, contracts.ErrAuth) {
			r.Token = contracts.Tokens{}
		}
		if x.write(tx, actor, &r) != nil {
			return out, internal
		}
		if err != nil {
			return out, err
		}
		h, err := x.index(tx, actor, &r)
		if err != nil {
			return out, err
		}
		h.liveLinks("bookmarks", ids)
		if x.write(tx, historyKey(actor, r.Owner), h) != nil {
			return out, internal
		}
		out.Message = fmt.Sprintf("X owner verified. Default page returned %d bookmarks. More available: %t. Prior history retained.", len(ids), next != "")
		return out, nil
	}
	sources := []string{"likes", "bookmarks"}
	if c.Source != "" {
		sources = []string{c.Source}
	}
	if c.Value == "more" && (c.Source == "" || r.Next[c.Source] == "") {
		return out, errors.New("choose a source with another page")
	}
	if r.Budget.ReservedCents+pageCents*len(sources) > r.monthly() {
		return out, exhausted
	}
	if r.Pages+len(sources) > r.daily() {
		return out, errors.New("daily X page limit reached")
	}
	api := x.client(tx, actor, id, &r)
	type page struct {
		ids  []string
		next string
	}
	pages := map[string]page{}
	for _, source := range sources {
		cursor := ""
		if c.Value == "more" {
			cursor = r.Next[source]
		}
		r.Pages++
		r.Budget.reserve("Sync · "+source, pageCents, time.Now())
		ids, next, e := api.Links(source, cursor)
		if e != nil {
			r.RetryAt = api.RetryAt
			if errors.Is(e, contracts.ErrAuth) {
				r.Token = contracts.Tokens{}
			}
			if x.write(tx, actor, &r) != nil {
				return out, internal
			}
			return out, fmt.Errorf("%s: %w", source, e)
		}
		pages[source] = page{ids, next}
	}
	// Capture the previous window before replacing it. A sync never rewinds
	// historical checkpoints, even when a refresh overlaps old pages.
	if actor == "admin" {
		h, err := x.index(tx, actor, &r)
		if err != nil {
			return out, internal
		}
		for src, page := range pages {
			h.liveLinks(src, page.ids)
			if _, exists := h.Next[src]; !exists || c.Value == "more" && h.Next[src] == r.Next[src] {
				h.Next[src] = page.next
			}
		}
		if x.write(tx, historyKey(actor, r.Owner), h) != nil {
			return out, internal
		}
	}
	// Replace only complete requested windows. No partial update when the
	// second source fails. A fresh sync starts a new recent-results window.
	for source, p := range pages {
		if c.Value == "sync" {
			r.IDs[source] = nil
		}
		seen := map[string]bool{}
		for _, id := range r.IDs[source] {
			seen[id] = true
		}
		for _, id := range p.ids {
			if !seen[id] {
				r.IDs[source] = append(r.IDs[source], id)
				seen[id] = true
			}
		}
		r.Next[source] = p.next
	}
	if actor == "admin" {
		x.candidates = nil
	}
	r.Updated = time.Now().UTC()
	report()
	return out, x.write(tx, actor, &r)
}
