package service

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

func TestUsageRollover(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	b := budget{Month: "2026-12", ReservedCents: 767}
	b.reserve("Thumbnails", 3, now)
	b.reserve("Thumbnails", 4, now)
	b.reserve("Imports", 3, now.Add(time.Minute))
	old, err := b.report("2026-12")
	if err != nil || old.ReservedCents != 774 || len(old.Features) != 1 || old.Features[0].Feature != "Thumbnails" || old.Features[0].Reservations != 2 || old.Days[0].Cents != 7 || old.Charge != nil {
		t.Fatal("historical estimates", old)
	}
	current, _ := b.report("")
	if b.ReservedCents != 3 || current.ReservedCents != 3 || len(current.Months) != 2 || current.Month != "2027-01" {
		t.Fatal(current)
	}
	for _, input := range []string{"NaN", "-1", "1e3", "0.0000004", "1.2.3", ""} {
		if _, err := parseUSD(input); err == nil {
			t.Fatal(input)
		}
	}
}

func TestUsageComparison(t *testing.T) {
	s, _ := previewFixture(t, nil)
	s.x.transport = xTransport(func(*http.Request) (int, string) { t.Fatal("report used X"); return 500, "" })
	tab := pairTestTab(t, s)
	var view struct {
		Report   XUsage
		Revision string
	}
	tab.send(uiRequest{Op: "usage"}, 200, &view)
	month := view.Report.Month
	cli := func(c Command, ok bool) Response {
		t.Helper()
		tx, _ := s.db.Begin()
		c.Op = "x"
		c.Value = "usage"
		out, err := s.execute(tx, "admin", c)
		if tx.Commit() != nil || (err == nil) != ok {
			t.Fatal(err)
		}
		return out
	}
	cli(Command{Month: month, ActualUSD: "0.0125"}, false)
	cli(Command{ActualUSD: "1", Confirm: true}, false)
	cli(Command{Month: "1999-01"}, false)
	req := uiRequest{Op: "prepare", Action: "usage", Month: month, ActualUSD: "0.0125", Revision: view.Revision}
	var approval struct{ Ticket string }
	tab.send(req, 200, &approval)
	if cli(Command{}, true).Usage.Charge != nil {
		t.Fatal("saved before confirmation")
	}
	confirm := uiRequest{Op: "confirm", Ticket: approval.Ticket}
	tab.send(confirm, 200, nil)
	tab.send(confirm, 403, nil)
	tab.send(req, 409, nil)
	tx, _ := s.db.Begin()
	var record xRecord
	if s.x.read(tx, "admin", &record) != nil {
		t.Fatal("storage")
	}
	record.Budget.reserve("Imports", 3, time.Now())
	record.Budget.observe(contracts.XPostRead, "123")
	if s.x.write(tx, "admin", record) != nil || tx.Commit() != nil {
		t.Fatal("write")
	}
	out := cli(Command{}, true)
	if out.Usage.ReservedCents != 3 || out.Usage.Charge.Micros != 12500 || out.Usage.Charge.EstimatedMicros != nil || !strings.Contains(out.Message, "$0.0125 actual · no resource estimate") {
		t.Fatal(out.Message)
	}
	out = cli(Command{Month: month, ActualUSD: "0.0125", Confirm: true}, true)
	if !strings.Contains(out.Message, "$0.0125 actual vs $0.005 estimated then · actual minus estimate $0.0075") {
		t.Fatal(out.Message)
	}
	cli(Command{Month: month, ActualUSD: "0", Confirm: true}, true)
	tab.send(uiRequest{Op: "usage"}, 200, &view)
	if a := view.Report.Charge; a.Micros != 0 || a.EstimatedMicros == nil || *a.EstimatedMicros != 5000 {
		t.Fatal("zero spend or frozen snapshot")
	}
}

func TestUsageReturnedResources(t *testing.T) {
	s, _ := previewFixture(t, []byte("0000ftypisom"))
	saveFixturePost(t, s)
	b := pairWithPosters(t, s, true)
	var snap uiSnapshot
	b.send(uiRequest{Op: "read"}, 200, &snap)
	id := snap.History.Rows[1].ID
	b.send(uiRequest{Op: "thumbnail", ID: id}, 200, nil)
	var a struct{ Ticket string }
	b.send(uiRequest{Op: "prepare", Action: "preview", ID: id, Revision: snap.Revisions[id]}, 200, &a)
	b.send(uiRequest{Op: "confirm", Ticket: a.Ticket}, 200, nil)
	var view struct {
		Report struct {
			EstimatedMicros, ReservedCents int
			Resources                      []struct{ Count int }
		}
	}
	w := b.send(uiRequest{Op: "usage"}, 200, &view)
	if view.Report.EstimatedMicros != 20000 || view.Report.ReservedCents != 3 || len(view.Report.Resources) != 3 {
		t.Fatal("expected a single post, user and media charge across inspection, thumbnail and preview", view)
	}
	if strings.Contains(w.Body.String(), "kaijo") || strings.Contains(w.Body.String(), "7_2") {
		t.Fatal("leaked resource identifiers")
	}
}

func TestResourceEstimateUTC(t *testing.T) {
	start := time.Date(2026, 12, 30, 23, 59, 0, 0, time.UTC)
	b := budget{Month: "2026-12", ReservedCents: 850}
	for _, kind := range []contracts.XResource{contracts.XOwned, contracts.XPostRead, contracts.XUserRead, contracts.XMediaRead} {
		b.observeAt(kind, "123", start)
		b.observeAt(kind, "123", start)
	}
	b.observeAt(contracts.XMediaRead, "456", start)
	b.observeAt(contracts.XOwned, "123", start.Add(time.Minute))
	b.observeAt(contracts.XOwned, "123", start.Add(25*time.Hour))
	prior, _ := b.report("2026-12")
	fresh, _ := b.report("")
	if prior.EstimatedMicros != 27000 || prior.ReservedCents != 850 || prior.TrackedFrom != start || fresh.EstimatedMicros != 1000 || fresh.ReservedCents != 0 || len(b.SeenResources) != 1 {
		t.Fatal(prior, fresh)
	}
}

func TestOwnedReadEstimate(t *testing.T) {
	s, _ := previewFixture(t, nil)
	b := pairWithPosters(t, s, true)
	s.x.transport = xTransport(func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/2/users/11/liked_tweets", "/2/users/11/bookmarks":
			return 200, `{"data":[{"id":"8","text":"plain"}],"meta":{"result_count":1}}`
		}
		t.Fatal("unexpected expansion")
		return 500, ""
	})
	var a struct{ Ticket string }
	b.send(uiRequest{Op: "prepare", Action: "full"}, 200, &a)
	b.send(uiRequest{Op: "confirm", Ticket: a.Ticket}, 200, nil)
	var view struct{ Report XUsage }
	b.send(uiRequest{Op: "usage"}, 200, &view)
	if view.Report.EstimatedMicros != 1000 || view.Report.ReservedCents != 12 || len(view.Report.Resources) != 1 || view.Report.Resources[0].Count != 1 {
		t.Fatal(view)
	}
}
