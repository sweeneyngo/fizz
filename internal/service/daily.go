package service

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
)

type dailyPlan struct {
	Monthly, Pages int
	Tasks          map[string]*dailyTask
	Alert          string
}
type dailyTask struct {
	Due, Last, AuditDue time.Time
	Scan                *membershipScan
	Attempts            int
	Result, Cursor      string
}

var dailyTasks = []string{"verify", "likes", "bookmarks"}

func (r *xRecord) monthly() int {
	if r.Daily != nil {
		return r.Daily.Monthly
	}
	return maxCents
}
func (r *xRecord) daily() int {
	if r.Daily != nil {
		return r.Daily.Pages
	}
	return pageLimit
}

func (x *liveX) configure(tx *sql.Tx, actor string, c Command, r *xRecord) (Response, error) {
	var out Response
	if actor != "admin" {
		return out, errors.New("Mac admin only")
	}
	if c.Enabled || c.Disabled {
		if !c.Confirm || c.Enabled == c.Disabled {
			return out, errors.New("confirm one schedule setting")
		}
		if c.Disabled {
			r.Daily = nil
		} else {
			if r.Owner == "" || r.Token.Access == "" {
				return out, notConnected
			}
			if c.BudgetCents < 1 || c.BudgetCents > 1000 || c.DayLimit < 1 || c.DayLimit > 500 {
				return out, errors.New("specify --budget-cents 1..1000 and --day-limit 1..500")
			}
			if r.Daily == nil {
				r.Daily = &dailyPlan{Tasks: map[string]*dailyTask{}}
				for _, k := range dailyTasks {
					r.Daily.Tasks[k] = &dailyTask{}
				}
			}
			r.Daily.Monthly = c.BudgetCents
			r.Daily.Pages = c.DayLimit
		}
		if x.write(tx, actor, r) != nil {
			return out, internal
		}
	}
	if r.Daily == nil {
		out.Message = "Daily checks off."
		return out, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Daily reads only · %d/%d cents reserved this UTC month · %d/%d pages today", r.Budget.ReservedCents, r.monthly(), r.Pages, r.daily())
	for _, k := range dailyTasks {
		task := r.Daily.Tasks[k]
		due := "tick"
		if !task.Due.IsZero() {
			due = task.Due.Local().Format("Jan 2 15:04 MST")
		}
		fmt.Fprintf(&b, "\n%-10s next %s  %s", k, due, task.Result)
	}
	if r.Daily.Alert != "" {
		fmt.Fprintf(&b, "\n%s", r.Daily.Alert)
	}
	if r.Token.Access == "" {
		b.WriteString("\nReconnect X to resume checks.")
	}
	out.Message = b.String()
	return out, nil
}

// Run a single bounded read transaction per tick. No CLI action, download,
// upload, label or retry of a media job can be supplied by a stored task.
func (s *Server) DailyTick(now time.Time) (string, error) {
	if s.x == nil {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.db.Begin()
	if e != nil {
		return "", internal
	}
	defer tx.Rollback()
	var r xRecord
	e = s.x.read(tx, "admin", &r)
	if e == sql.ErrNoRows {
		return "", nil
	}
	if e != nil {
		return "", internal
	}
	if r.Daily == nil || r.Token.Access == "" || now.Before(r.RetryAt) {
		return "", nil
	}
	var paused bool
	if tx.QueryRow("SELECT coalesce(json_extract(CAST(data AS TEXT),'$.Paused'),0) FROM users WHERE name='admin'").Scan(&paused) != nil {
		return "", internal
	}
	if paused {
		return "", nil
	}
	plan := r.Daily
	taskName := ""
	for _, name := range dailyTasks {
		if !now.Before(plan.Tasks[name].Due) {
			taskName = name
			break
		}
	}
	if taskName == "" {
		return "", nil
	}
	task := plan.Tasks[taskName]
	var notice string
	switch taskName {
	case "verify":
		var checked Response
		checked, e = s.execute(tx, "admin", Command{Op: "personal", Value: "x-reconcile", Confirm: true})
		if e == nil {
			task.Result = strings.SplitN(checked.Message, "\n", 2)[0]
		}
	case "likes", "bookmarks":
		notice, e = s.x.dailyFeed(tx, &r, taskName, task, now)
	}
	if errors.Is(e, internal) {
		return "", internal
	}
	// Reload to preserve the rotated OAuth token, cooldown and reservations.
	var saved xRecord
	if s.x.read(tx, "admin", &saved) != nil || saved.Owner != r.Owner {
		return "", internal
	}
	saved.Daily = plan
	task.Due = now.Add(24 * time.Hour)
	if e != nil {
		task.Attempts++
		task.Result = e.Error()
		if errors.Is(e, exhausted) {
			task.Due = time.Date(now.UTC().Year(), now.UTC().Month()+1, 1, 0, 0, 0, 0, time.UTC)
		} else if errors.Is(e, dayFull) {
			task.Due = now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		} else if (errors.Is(e, contracts.ErrProvider) || errors.Is(e, contracts.ErrRate)) && task.Attempts <= 3 {
			task.Due = now.Add([]time.Duration{5 * time.Minute, 30 * time.Minute, 2 * time.Hour}[task.Attempts-1])
			if saved.RetryAt.After(task.Due) {
				task.Due = saved.RetryAt
			}
			task.Result += ". Retry scheduled."
		}
		if task.Attempts >= 4 && task.Cursor != "" && errors.Is(e, contracts.ErrProvider) {
			// A rejected continuation must not strand discovery. Forget partial
			// absence evidence and retry from the first page tomorrow.
			task.Cursor = ""
			task.Scan = nil
			task.Result += ". Restarting from the newest page next check."
		}
		if task.Attempts == 1 || task.Attempts == 4 {
			notice = "A daily check needs attention. Run x schedule."
		}
	} else {
		task.Attempts = 0
		task.Last = now
		if task.Cursor != "" {
			task.Due = now.Add(5 * time.Minute)
		}
	}
	h, err := s.x.index(tx, "admin", &saved)
	if err != nil {
		return "", err
	}
	counts := map[string]int{}
	for _, row := range h.Rows {
		if !h.inactive(row) {
			counts[row.State]++
		}
	}
	alert := ""
	if counts["attention"]+counts["failed"]+counts["review"] > 0 {
		alert = fmt.Sprintf("%d for review, %d failed, %d source or destination alerts. Run x inbox.", counts["review"], counts["failed"], counts["attention"])
	}
	if alert != "" && alert != plan.Alert {
		notice = strings.TrimSpace(notice + " " + alert)
	}
	plan.Alert = alert
	if s.x.write(tx, "admin", &saved) != nil || tx.Commit() != nil {
		return "", internal
	}
	return notice, nil
}

var dayFull = errors.New("daily X page limit reached")

// Keep a separate continuation for each feed. Reaching a known post is
// enough to end incremental discovery. The older backfill is independent.
func (x *liveX) dailyFeed(tx *sql.Tx, r *xRecord, src string, t *dailyTask, now time.Time) (string, error) {
	var client string
	if x.read(tx, "client", &client) != nil {
		return "", internal
	}
	h, e := x.index(tx, "admin", r)
	if e != nil {
		return "", internal
	}
	r.Budget.rollover(now)
	if d := now.UTC().Format(time.DateOnly); r.Day != d {
		r.Day = d
		r.Pages = 0
	}
	if r.Pages >= r.daily() {
		return "", dayFull
	}
	if r.Budget.ReservedCents+pageCents > r.monthly() {
		return "", exhausted
	}
	r.Pages++
	r.Budget.reserve("Daily · "+src, pageCents, now)
	api := x.client(tx, "admin", client, r)
	ids, next, err := api.Links(src, t.Cursor)
	r.RetryAt = api.RetryAt
	if errors.Is(err, contracts.ErrAuth) {
		r.Token = contracts.Tokens{}
	}
	if x.write(tx, "admin", r) != nil {
		return "", internal
	}
	if err != nil {
		return "", err
	}
	if t.Cursor == "" && !now.Before(t.AuditDue) {
		t.Scan = h.beginScan(now)
	}
	fresh := 0
	known := false
	for _, id := range ids {
		row := h.Rows[id+"/"]
		if row == nil {
			fresh++
		} else if strings.Contains(row.Sources, src) {
			known = true
		}
	}
	h.liveLinks(src, ids)
	t.Result = fmt.Sprintf("%d links returned, %d new posts", len(ids), fresh)
	first := t.Cursor == ""
	notice := ""
	if fresh > 0 {
		notice = fmt.Sprintf("%d new links ready for review.", fresh)
	}
	if first && len(ids) == 0 {
		for _, row := range h.Rows {
			if strings.Contains(row.Sources, src) {
				t.Result = "Empty response. Saved links retained. Coverage uncertain."
				if h.LastError[src] != t.Result {
					notice = "An empty feed was returned. Previous links kept."
				}
				h.LastError[src] = t.Result
				break
			}
		}
	} else if first && len(ids) > 0 {
		delete(h.LastError, src)
	}
	if first {
		if _, ok := h.Next[src]; !ok {
			h.Next[src] = next
		}
	}
	if next != "" && (next == t.Cursor || len(ids) == 0 || t.Scan != nil && t.Scan.Cursors[next]) {
		t.Scan = nil
		t.Cursor = ""
		return "", errors.New("incomplete feed, will restart")
	}
	if t.Scan != nil {
		a := t.Scan
		for _, id := range ids {
			a.Seen[id] = true
		}
		if next != "" {
			a.Cursors[next] = true
			t.Result += fmt.Sprintf(". Checking membership, %d seen", len(a.Seen))
		} else {
			if len(ids) > 0 && h.finishScan(src, a) {
				t.Result += fmt.Sprintf(". Membership checked across %d posts", len(a.Seen))
				t.AuditDue = now.Add(14 * 24 * time.Hour)
			} else if len(a.Seen) > 0 {
				t.Result += ". Coverage uncertain, saved links retained"
				h.LastError[src] = t.Result
				t.AuditDue = now.Add(14 * 24 * time.Hour)
			}
			t.Scan = nil
		}
	} else if known {
		next = ""
	}
	t.Cursor = next
	if x.write(tx, historyKey("admin", r.Owner), h) != nil {
		return "", internal
	}
	return notice, nil
}
