package service

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/providers"
)

// Stored inside the existing encrypted budget. No post IDs, URLs or credentials.
type usageMonth struct {
	TrackedFrom    time.Time
	Resources      map[contracts.XResource]XResourceLine
	Opening        int
	Features, Days map[string]XUsageLine
	Charge         *XCharge
}

// X lists prices per resource, not per HTTP request. Freeze rates at read
// time so a later price change cannot rewrite a past month's estimate.
func (b *budget) observe(kind contracts.XResource, id string) {
	b.observeAt(kind, id, time.Now().UTC())
}

func (b *budget) observeAt(kind contracts.XResource, id string, now time.Time) {
	var micros int64
	switch kind {
	case contracts.XOwned:
		micros = 1000
	case contracts.XPostRead, contracts.XMediaRead:
		micros = 5000
	case contracts.XUserRead:
		micros = 10000
	default:
		return
	}
	now = now.UTC()
	b.rollover(now)
	day := now.Format(time.DateOnly)
	if b.ResourceDay != day || b.SeenResources == nil {
		b.ResourceDay = day
		b.SeenResources = map[string]bool{}
	}
	// Keep only daily fingerprints inside the encrypted record. Never expose
	// these, post IDs, handles or URLs in reports.
	key := providers.Sum([]byte(day + "/" + string(kind) + "/" + id))
	if b.SeenResources[key] {
		return
	}
	b.SeenResources[key] = true
	m := b.Usage[b.Month]
	if m.Resources == nil {
		m.Resources = map[contracts.XResource]XResourceLine{}
		m.TrackedFrom = now
	}
	line := m.Resources[kind]
	line.Resource = string(kind)
	line.Count++
	line.Micros += micros
	m.Resources[kind] = line
}

func (b *budget) initMonth() {
	if b.Month == "" {
		return
	}
	if b.Usage == nil {
		b.Usage = make(map[string]*usageMonth)
	}
	if b.Usage[b.Month] == nil {
		b.Usage[b.Month] = &usageMonth{Opening: b.ReservedCents, Features: map[string]XUsageLine{}, Days: map[string]XUsageLine{}}
	}
}

func (b *budget) reserve(feature string, cents int, now time.Time) {
	b.rollover(now)
	m := b.Usage[b.Month]
	add := func(lines map[string]XUsageLine, key string) {
		line := lines[key]
		line.Feature = key
		line.Reservations++
		line.Cents += cents
		lines[key] = line
	}
	add(m.Features, feature)
	add(m.Days, now.UTC().Format(time.DateOnly))
	b.ReservedCents += cents
}

func (b *budget) report(month string) (*XUsage, error) {
	if month == "" {
		month = b.Month
	}
	m := b.Usage[month]
	if m == nil {
		return nil, errors.New("no records for that UTC month")
	}
	u := &XUsage{Month: month, Charge: m.Charge, TrackedFrom: m.TrackedFrom}
	for _, line := range m.Resources {
		u.Resources = append(u.Resources, line)
		u.EstimatedMicros += line.Micros
	}
	sort.Slice(u.Resources, func(i, j int) bool { return u.Resources[i].Resource < u.Resources[j].Resource })
	for key := range b.Usage {
		u.Months = append(u.Months, key)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(u.Months)))
	// Earlier reservations still count toward the limit, but have no feature.
	u.ReservedCents = m.Opening
	for _, line := range m.Features {
		u.Features = append(u.Features, line)
		u.ReservedCents += line.Cents
	}
	sort.Slice(u.Features, func(i, j int) bool {
		a, b := u.Features[i], u.Features[j]
		if a.Cents == b.Cents {
			return a.Feature < b.Feature
		}
		return a.Cents > b.Cents
	})
	for _, line := range m.Days {
		u.Days = append(u.Days, line)
	}
	sort.Slice(u.Days, func(i, j int) bool { return u.Days[i].Feature > u.Days[j].Feature })
	return u, nil
}

var dollarInput = regexp.MustCompile("^[0-9]{1,7}([.][0-9]{1,6})?$")

func parseUSD(value string) (int64, error) {
	if !dollarInput.MatchString(value) {
		return 0, errors.New("enter nonnegative USD with up to six decimal places")
	}
	whole, fraction, _ := strings.Cut(value, ".")
	return strconv.ParseInt(whole+fraction+strings.Repeat("0", 6-len(fraction)), 10, 64)
}

func usd(micros int64) string {
	if micros < 0 {
		return "-" + usd(-micros)
	}
	return fmt.Sprintf("$%d.%02d", micros/1000000, micros%1000000/10000) + strings.TrimRight(fmt.Sprintf("%04d", micros%10000), "0")
}
func usageText(u *XUsage) string {
	var out strings.Builder
	fmt.Fprintf(&out, "X usage · %s UTC · %s reserved locally\n", u.Month, usd(int64(u.ReservedCents)*10000))
	if len(u.Resources) > 0 {
		fmt.Fprintf(&out, "Estimated resource cost since %s · %s\n", u.TrackedFrom.UTC().Format(time.RFC3339), usd(u.EstimatedMicros))
		for _, line := range u.Resources {
			fmt.Fprintf(&out, "%s · %d · %s\n", line.Resource, line.Count, usd(line.Micros))
		}
	}
	if a := u.Charge; a != nil {
		fmt.Fprintf(&out, "X spend entered %s · %s actual", a.Recorded.UTC().Format(time.RFC3339), usd(a.Micros))
		if a.EstimatedMicros != nil {
			fmt.Fprintf(&out, " vs %s estimated then · actual minus estimate %s\n", usd(*a.EstimatedMicros), usd(a.Micros-*a.EstimatedMicros))
		} else {
			out.WriteString(" · no resource estimate saved with this entry\n")
		}
	} else {
		out.WriteString("X spend unknown. Record the app total with --month YYYY-MM --actual-usd AMOUNT --confirm.\n")
	}
	table := func(title string, lines []XUsageLine) {
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&out, "\n%-30s %12s %12s\n", title, "Reservations", "Reserved")
		for _, l := range lines {
			count := "–"
			if l.Reservations > 0 {
				count = strconv.Itoa(l.Reservations)
			}
			fmt.Fprintf(&out, "%-30s %12s %12s\n", l.Feature, count, usd(int64(l.Cents)*10000))
		}
	}
	table("Feature", u.Features)
	table("Tracked days · UTC", u.Days)
	return strings.TrimSpace(out.String())
}

func (x *liveX) usage(tx *sql.Tx, actor string, r *xRecord, c Command) (Response, error) {
	var out Response
	u, err := r.Budget.report(c.Month)
	if err != nil {
		return out, err
	}
	if c.ActualUSD != "" {
		if !c.Confirm || c.Month == "" {
			return out, errors.New("specify --month YYYY-MM and --confirm to record X spend")
		}
		amount, err := parseUSD(c.ActualUSD)
		if err != nil {
			return out, err
		}
		u.Charge = &XCharge{Micros: amount, Recorded: time.Now().UTC()}
		if len(u.Resources) > 0 {
			estimate := u.EstimatedMicros
			u.Charge.EstimatedMicros = &estimate
		}
		r.Budget.Usage[u.Month].Charge = u.Charge
		if x.write(tx, actor, r) != nil {
			return out, internal
		}
	}
	out.Usage = u
	out.Message = usageText(u)
	return out, nil
}

func lookupFeature(action string) string {
	switch action {
	case "inspect":
		return "Inspect links"
	case "assess":
		return "Classification"
	case "import", "resolve":
		return "Imports"
	case "retry":
		return "Retries"
	case "x-long":
		return "Long videos"
	default:
		return "Source verification"
	}
}
