package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"golang.org/x/term"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"
)

const usage = `Fizz | private media review
  import FILE... [--json]       stage JPEG, PNG, GIF or MP4 (128 MiB each)
  list --source manual          show ID | rescore ID
  thresholds 90                 set manual NSFW floor (%), lower scores need review
  label ID SFW|NSFW|reset       override or restore model decision
  queue ID --album Artwork --confirm    share original in background
  approve ID --album Artwork --confirm  share original now
  jobs [--watch]                cancel ID | dismiss ID
  immich-check                  verify local test album (read-only)
  probe https://HOST            check personal Immich (hidden API key)
Personal Immich (Mac admin)
  personal connect https://HOST --confirm   create private Fizz Test album
  personal status                verify destination and owner
  personal library --confirm     verify tracked copies and retire album tracking
  personal tags --enabled|--disabled --confirm  label new uploads
  personal tag ID --confirm      verify or retry a Fizz upload label
  personal x-scan --confirm --json    check saved posts, return short-lived attachment handles
  personal x-import HANDLE --confirm   confirm rights and permitted retention, classify and tag
  personal x-verify --confirm          verify tracked Immich uploads without X reads
  personal x-long --confirm --json     reconcile and find remaining long clips
  personal x-reconcile --confirm       check tracked sources and report changes
  personal test --confirm        upload a generated PNG
  personal upload ID --confirm   send one reviewed manual import
  personal disconnect --confirm  forget key locally, keep remote files
Private X links
  x setup                       register public client ID locally
  x connect --confirm           confirm approved use and existing spend limits
  x usage [--month YYYY-MM] [--json]   X estimates and reported spend
  x usage --month YYYY-MM --actual-usd AMOUNT --confirm   record app spend locally
  x status | x disconnect       inspect or remove local grant
  x sync [--source likes|bookmarks]    read latest ten results per source
  x more --source likes|bookmarks      read the next ten
  x list [--source likes|bookmarks]    list private post links
X import history (Mac admin)
  ui CODE [--thumbnails]          pair the local review UI at http://127.0.0.1:18787/ui/
  x refresh --confirm             replace membership from both feeds, keep history
  x current                       list current posts including completed ones
  x check-bookmarks --confirm     verify owner and default page (52 cents reserved)
  x inbox [--status review]        interactive review with resume
  x schedule                      show daily discovery and verification
  x schedule --enabled --budget-cents 1000 --day-limit 500 --confirm
  x schedule --disabled --confirm  turn off scheduled reads
  x history [--status STATE] [--source likes|bookmarks] [--page N]
  x queue | x review | x detail ID   pending work, review list, or full timeline
  x backfill --source likes|bookmarks|folders [--restart] [--page-size N] --confirm   save one older page of links
  x inspect [ID] --confirm       check post metadata, no media download
  x assess ID --confirm         classify a single attachment without uploading
  x import ID --confirm         approve one attachment for the Immich library
  x retry ID --confirm          retry a failed step
  x resolve ID SFW|NSFW --confirm   approve a reviewed file for the library
  x skip ID --confirm | x reopen ID --confirm
  --budget-cents N --day-limit N    local cumulative caps for this request only
Generated test workflow
  login                         read one-time invite from stdin
  connect x|immich              disconnect x|immich
  config sync --source likes|bookmarks --enabled|--disabled
  config album --album Artwork --enabled --confirm
  config delegate|cleanup|refresh|poll --enabled|--disabled [--confirm]
  sync [--all]                  pause | resume | reconcile
  list [--user me|all] [--source likes|bookmarks] [--status pending] [--since YYYY-MM-DD]
  show ID                       label ID SFW|NSFW --file N
  approve ID [--album Artwork]  dismiss ID | retry ID
  approve --all --user me --dry-run  (replace --dry-run with --album Artwork --confirm)
  status                        add --json for structured output`

func parse(args []string) (c Command, j bool, e error) {
	if len(args) == 0 {
		return c, false, errors.New(usage)
	}
	c.Op = args[0]
	args = args[1:]
	take := func() string {
		if len(args) == 0 || strings.HasPrefix(args[0], "-") {
			return ""
		}
		v := args[0]
		args = args[1:]
		return v
	}
	switch c.Op {
	case "thresholds":
		c.Value = take()
	case "label":
		c.ID = take()
		c.Value = take()
	case "personal":
		c.Value = take()
		if c.Value == "connect" {
			c.Source = take()
		} else if c.Value == "upload" || c.Value == "tag" || c.Value == "x-import" {
			c.ID = take()
		}
	case "simulate":
		c.Value = take()
		c.ID = take()
	case "x":
		c.Value = take()
		switch c.Value {
		case "detail", "inspect", "assess", "import", "retry", "resolve", "skip", "reopen":
			c.ID = take()
		}
		if c.Value == "resolve" {
			c.Label = Label(take())
		}
	case "config", "connect", "disconnect":
		c.Value = take()
	case "queue", "cancel", "rescore", "approve", "dismiss", "show", "retry":
		c.ID = take()
	}
	f := flag.NewFlagSet("fizz", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	if c.Op == "x" && c.Value == "usage" {
		f.StringVar(&c.Month, "month", "", "")
		f.StringVar(&c.ActualUSD, "actual-usd", "", "")
	}
	if c.Op == "x" || c.Op == "personal" && (c.Value == "x-reconcile" || c.Value == "x-long") {
		f.IntVar(&c.BudgetCents, "budget-cents", 0, "")
		f.IntVar(&c.DayLimit, "day-limit", 0, "")
	}
	if c.Op == "x" {
		f.BoolVar(&c.Restart, "restart", false, "")

		f.IntVar(&c.PageSize, "page-size", 0, "")
		f.IntVar(&c.Page, "page", 0, "")
	}
	for k, p := range map[string]*string{"source": &c.Source, "album": &c.Album, "status": &c.Status, "since": &c.Since, "file": &c.File, "user": &c.User} {
		if c.Op == "personal" && k == "source" {
			continue
		}
		f.StringVar(p, k, *p, "")
	}
	for k, p := range map[string]*bool{"json": &j, "all": &c.All, "confirm": &c.Confirm, "enabled": &c.Enabled, "disabled": &c.Disabled, "dry-run": &c.DryRun} {
		f.BoolVar(p, k, false, "")
	}
	if f.Parse(args) != nil || f.NArg() != 0 {
		return c, false, errors.New("invalid arguments, see fizz help")
	}
	return
}
func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(usage)
		return nil
	}
	if args[0] == "ui" {
		thumbs := len(args) == 3 && args[2] == "--thumbnails"
		if !thumbs && len(args) != 2 || os.Getenv("FIZZ_URL") != "http://127.0.0.1:18787" {
			return errors.New("open http://127.0.0.1:18787/ui/ and run local/fizz admin ui CODE")
		}
		return request(Command{Op: "ui", ID: args[1], Enabled: thumbs}, false, nil, nil)
	}
	if args[0] == "probe" {
		return probe(args[1:])
	}
	if args[0] == "import" {
		return batch(args[1:])
	}
	if len(args) == 2 && args[0] == "jobs" && args[1] == "--watch" {
		return watch()
	}
	c, j, e := parse(args)
	if e != nil {
		return e
	}
	if c.Op == "x" && c.Value == "inbox" {
		if !term.IsTerminal(0) || j || c.Confirm || c.All {
			return errors.New("use x inbox in an interactive terminal")
		}
		return inbox(os.Stdin, os.Stdout, c, func(cmd Command) (Response, error) {
			var response Response
			err := send(cmd, false, nil, nil, &response)
			return response, err
		}, openPost)
	}
	if c.Op == "personal" && c.Value == "connect" {
		if !c.Confirm || !contracts.ValidOrigin(c.Source) || os.Getenv("FIZZ_URL") != "http://127.0.0.1:18787" || !term.IsTerminal(0) {
			return errors.New("use local/fizz admin personal connect https://HOST --confirm in Terminal")
		}
		fmt.Fprintf(os.Stderr, "Create a private Fizz Test album at %s and save the key encrypted on this Mac. API key (hidden): ", c.Source)
		key, err := term.ReadPassword(0)
		fmt.Fprintln(os.Stderr)
		if err != nil || len(key) == 0 {
			return errors.New("API key required")
		}
		c.PersonalKey = string(key)
		clear(key)
	}
	return request(c, j, nil, nil)
}
func request(c Command, j bool, media *uploadInput, observe func([]*Item)) error {
	return send(c, j, media, observe, nil)
}
func send(c Command, j bool, media *uploadInput, observe func([]*Item), response *Response) error {
	base := os.Getenv("FIZZ_URL")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	u, e := url.Parse(base)
	if e != nil || u.User != nil || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return errors.New("use HTTPS or loopback FIZZ_URL")
	}
	dir := os.Getenv("FIZZ_HOME")
	if dir == "" {
		root, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		dir = filepath.Join(root, "fizz")
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	path := filepath.Join(dir, "session")
	var secret []byte
	endpoint := "/command"
	if c.Op == "login" {
		endpoint = "/login"
		if term.IsTerminal(0) {
			fmt.Fprint(os.Stderr, "Invite: ")
			secret, e = term.ReadPassword(0)
			fmt.Fprintln(os.Stderr)
		} else {
			secret, e = io.ReadAll(io.LimitReader(os.Stdin, 128))
		}
	} else {
		secret, e = os.ReadFile(path)
		if e != nil || !bytes.HasPrefix(secret, []byte(base+"\n")) {
			return errors.New("run fizz login for this server")
		}
		secret = secret[len(base)+1:]
	}
	if e != nil || len(bytes.TrimSpace(secret)) != 64 {
		return errors.New("invalid login")
	}
	payload, _ := json.Marshal(c)
	var body io.Reader = bytes.NewReader(payload)
	if media != nil {
		body = media.reader
		endpoint = "/import"
	}
	req, e := http.NewRequest("POST", base+endpoint, body)
	if e != nil {
		return errors.New("invalid address")
	}
	if media != nil {
		req.ContentLength = media.size
	}
	req.Header.Set("Authorization", "Bearer "+string(bytes.TrimSpace(secret)))
	client := http.Client{Timeout: 9 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return errors.New("cannot contact Fizz")
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if e != nil {
		return errors.New("response failed")
	}
	if res.StatusCode != 200 {
		if res.StatusCode == 400 || res.StatusCode == 401 {
			return errors.New(strings.TrimSpace(string(b)))
		}
		return fmt.Errorf("server returned %d", res.StatusCode)
	}
	if c.Op == "login" {
		if len(b) != 64 {
			return errors.New("bad session response")
		}
		tmp, e := os.CreateTemp(dir, "login-")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		_, e = tmp.Write(append([]byte(base+"\n"), b...))
		if tmp.Close() != nil || e != nil {
			return errors.New("cannot save login")
		}
		return os.Rename(tmp.Name(), path)
	}
	var out Response
	if json.Unmarshal(b, &out) != nil {
		return errors.New("bad response")
	}
	if c.Op == "x" && c.Value == "connect" && out.Launch != "" {
		if base != "http://127.0.0.1:18787" || !strings.HasPrefix(out.Launch, base+"/x/start?request=") {
			return errors.New("unexpected OAuth destination")
		}
		if exec.Command("/usr/bin/open", out.Launch).Run() != nil {
			return errors.New("cannot open default Mac browser")
		}
		fmt.Println("Authorize read-only access in the browser, then run x status and x sync.")
		return nil
	}
	if response != nil {
		*response = out
		return nil
	}
	if observe != nil {
		observe(out.Items)
		return nil
	}
	if c.Op == "jobs" && !j {
		report(out.Items)
		return nil
	}
	if j {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	if out.Message != "" {
		fmt.Println(out.Message)
		return nil
	}
	if x := out.Live; x != nil {
		fmt.Printf("X read-only  configured=%t connected=%t likes=%d bookmarks=%d more-likes=%t more-bookmarks=%t pages-today=%d/%d reserved-cents=%d/%d\n", x.Configured, x.Connected, x.Likes, x.Bookmarks, x.MoreLikes, x.MoreBookmarks, x.PagesToday, x.DailyLimit, x.ReservedCents, x.MonthlyLimit)
		for _, i := range out.Items {
			fmt.Printf("%s  likes=%t bookmarks=%t\n", i.URL, i.Sources["likes"], i.Sources["bookmarks"])
		}
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	defer w.Flush()
	for _, s := range out.Status {
		fmt.Fprintf(w, "Manual threshold  NSFW ≥%d%%, SFW only by your label\n", s.SensitiveMin)
		fmt.Fprintf(w, "%s\tdestination=%s classifier=%s fixture-feed=%t immich=%t paused=%t album=%s cleanup=%t delegate=%t refresh=%t poll=%t likes=%t bookmarks=%t\tassets=%d uploads=%d classified=%d removed=%d\n", s.User, s.Destination, s.Classifier, s.X, s.Immich, s.Paused, s.Album, s.Cleanup, s.Delegate, s.Refresh, s.Poll, s.Sources["likes"], s.Sources["bookmarks"], s.Assets, s.Uploads, s.Inferences, s.Removals)
	}
	if len(out.Items) > 0 {
		fmt.Fprintln(w, "OWNER\tPOST\tSTATE\tSOURCES\tFILES")
	}
	for _, i := range out.Items {
		var sources []string
		for _, s := range []string{"likes", "bookmarks", "manual"} {
			if i.Sources[s] {
				sources = append(sources, s)
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\n", i.Owner, i.ID, i.State, strings.Join(sources, ","), len(i.Files))
		if v := i.Import; v != nil {
			f := i.Files[0]
			fmt.Fprintf(w, "  %s  %s  queued=%t", f.MIME, f.Effective(), v.Queued)
			if f.Risk != nil {
				fmt.Fprintf(w, "  NSFW score %.2f%%", *f.Risk*100)
			} else {
				fmt.Fprint(w, "  score unavailable")
			}
			if v.Similar != "" {
				fmt.Fprint(w, "  similar to ", v.Similar)
			}
			fmt.Fprintln(w)
		}
		if c.Op == "show" || c.Op == "label" {
			fmt.Fprintln(w, i.Author, i.Date.Format(time.DateOnly), i.URL)
			if i.Error != "" {
				fmt.Fprintln(w, i.Error)
			}
			for _, a := range i.Files {
				confidence := "unknown"
				if a.Confidence > 0 {
					confidence = fmt.Sprintf("%.2f%%", 100*a.Confidence)
				}
				fmt.Fprintf(w, "  %s %s %s %s %s override=%s asset=%s verified=%t\n", a.ID, a.MIME, a.Label, confidence, a.Model, a.Override, a.Asset, a.Verified)
			}
		}
	}
	if len(out.Items)+len(out.Status) == 0 {
		if c.Op == "list" || c.DryRun {
			fmt.Println("No matches")
		} else {
			if (c.Op == "connect" || c.Op == "disconnect") && c.Value == "x" {
				fmt.Println("Generated feed only. Use x status for the live X connection.")
			} else {
				fmt.Println("OK")
			}
		}
	}
	return nil
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
