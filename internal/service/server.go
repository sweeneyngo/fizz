package service

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"github.com/sweeneyngo/fizz/internal/localimmich"
	"github.com/sweeneyngo/fizz/internal/providers"
	"io"
	_ "modernc.org/sqlite"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Server struct {
	browser           browserAccess
	personalVault     *contracts.Vault
	personalTransport http.RoundTripper
	x                 *liveX
	mu                sync.Mutex
	db                *sql.DB
	faults            bool
	local             *localimmich.Config
	model             providers.Classifier
}

// A backup reads the live database. Let a save and a backup wait for each
// other. SQLite otherwise fails at once.
const waitForLock = "_pragma=busy_timeout(10000)"

func Open(path string, faults bool) (*Server, error) {
	db, e := sql.Open("sqlite", path+"?"+waitForLock)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`CREATE TABLE IF NOT EXISTS users(
 name TEXT PRIMARY KEY, invite BLOB, session BLOB, expires INTEGER, data BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS staged(owner TEXT,id TEXT,body BLOB NOT NULL,PRIMARY KEY(owner,id));
 CREATE TABLE IF NOT EXISTS audit(at INTEGER,actor TEXT,subject TEXT,op TEXT,item TEXT,success INTEGER);`)
	if e != nil {
		db.Close()
		return nil, e
	}
	return &Server{db: db, faults: faults, model: providers.Mock{}}, nil
}

// Bind once, preventing a fixture session or a replaced local identity from
// silently inheriting approvals for another destination.
func (s *Server) Bind(c *localimmich.Config) error {
	binding := "fixture"
	if c != nil {
		if s.faults || c.Validate() != nil {
			return errors.New("invalid local mode")
		}
		binding = c.Album + "/" + c.Users["admin"].ID + "/" + c.Users["member"].ID
	}
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("CREATE TABLE IF NOT EXISTS destination (id INTEGER PRIMARY KEY CHECK(id=1),binding TEXT NOT NULL)"); e != nil {
		return e
	}
	var stored string
	e = tx.QueryRow("SELECT binding FROM destination WHERE id=1").Scan(&stored)
	if e == sql.ErrNoRows {
		var count int
		if e = tx.QueryRow("SELECT count(*) FROM users").Scan(&count); e != nil {
			return e
		}
		if c != nil && count > 0 {
			return errors.New("use a new database for local Immich")
		}
		if _, e = tx.Exec("INSERT INTO destination VALUES(1,?)", binding); e != nil {
			return e
		}
	} else if e != nil || binding != stored {
		return errors.New("destination mismatch")
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	s.local = c
	return nil
}
func (s *Server) UseClassifier(c providers.Classifier) { s.model = c }
func (s *Server) prepare(u *Account) {
	u.thresholds()
	u.Feed.Local = s.local != nil
	u.active = s.model.Version()
	for _, i := range u.Queue {
		if i.State != Pending && i.State != Failed {
			continue
		}
		for n, f := range i.Files {
			if !f.Verified && !f.Override.Confirmed() && f.Model != u.active {
				if i.State == Failed {
					i.Move(Pending)
					i.CleanupSources = nil
					i.Error = "classifier changed, sync and review before approval"
				}
				if i.Import != nil {
					i.Import.Queued = false
					i.Error = "model changed, rescore and review"
				}
				i.Files[n].Result = Result{Label: Review, Model: u.active}
			}
		}
	}
}
func (s *Server) Close() error { return s.db.Close() }
func token() string            { var b [32]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func digest(t string) []byte   { h := sha256.Sum256([]byte(t)); return h[:] }
func (s *Server) Invite(name string, w io.Writer) error {
	if name != "admin" && name != "member" {
		return errors.New("expected admin or member")
	}
	t := token()
	data, _ := json.Marshal(newAccount(name))
	if _, e := io.WriteString(w, t+"\n"); e != nil {
		return e
	}
	_, e := s.db.Exec(`INSERT INTO users(name,invite,data) VALUES(?,?,?) ON CONFLICT(name)
 DO UPDATE SET invite=excluded.invite,session=NULL,expires=NULL`, name, digest(t), data)
	return e
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/healthz" && r.Method == "GET" {
		w.WriteHeader(204)
		return
	}
	if s.x != nil && strings.HasPrefix(r.URL.Path, "/ui/") {
		s.serveUI(w, r)
		return
	}
	if s.x != nil && (r.URL.Path == "/callback" || strings.HasPrefix(r.URL.Path, "/x/")) {
		s.xHTTP(w, r)
		return
	}
	auth := r.Header.Get("Authorization")
	if r.Method != "POST" || !strings.HasPrefix(auth, "Bearer ") || len(auth) != 71 {
		http.Error(w, "login required", 401)
		return
	}
	hash := digest(auth[7:])
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	if r.URL.Path == "/login" {
		t := token()
		res, e := s.db.Exec("UPDATE users SET invite=NULL,session=?,expires=? WHERE invite=?", digest(t), now+86400*30, hash)
		if e != nil {
			http.Error(w, "database unavailable", 500)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			http.Error(w, "invalid invite", 401)
			return
		}
		io.WriteString(w, t)
		return
	}
	if r.URL.Path != "/command" && r.URL.Path != "/import" {
		http.NotFound(w, r)
		return
	}
	tx, e := s.db.Begin()
	if e != nil {
		http.Error(w, "database unavailable", 500)
		return
	}
	defer tx.Rollback()
	var actor string
	if tx.QueryRow("SELECT name FROM users WHERE session=? AND expires>?", hash, now).Scan(&actor) != nil {
		http.Error(w, "login required", 401)
		return
	}
	var c Command
	if r.URL.Path == "/import" {
		c.Op = "import"
		if r.ContentLength > MaxImport {
			http.Error(w, "file exceeds 128 MiB", 400)
			return
		}
		if r.ContentLength > 0 {
			c.Media = make([]byte, int(r.ContentLength))
			_, e = io.ReadFull(r.Body, c.Media)
		} else {
			c.Media, e = io.ReadAll(http.MaxBytesReader(w, r.Body, MaxImport))
		}
		if e != nil {
			http.Error(w, "invalid upload or over 128 MiB", 400)
			return
		}
	} else {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "bad command", 400)
			return
		}
	}
	if c.Op == "ui" && s.x != nil {
		s.pairUI(w, actor, hash, c.ID, c.Enabled)
		return
	}
	out, err := s.execute(tx, actor, c)
	if errors.Is(err, internal) || tx.Commit() != nil {
		http.Error(w, "database unavailable", 500)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

var internal = errors.New("storage failure")

func (s *Server) execute(tx *sql.Tx, actor string, c Command) (Response, error) {
	var out Response
	if c.Op == "approve" && c.All && c.User == "" {
		return out, errors.New("specify --user for bulk approval")
	}
	if c.User == "" || c.User == "me" {
		c.User = actor
	}
	if c.Op == "x" && !historyOp(c.Value) {
		if s.x == nil {
			return out, errors.New("live X requires the local Mac server")
		}
		return s.x.command(tx, actor, c)
	}
	if c.Op == "sync" && c.All {
		c.User = "all"
	}
	names := []string{c.User}
	if c.User == "all" {
		if actor != "admin" || c.Op != "list" && c.Op != "status" && c.Op != "sync" {
			return out, errors.New("select one authorized user")
		}
		names = []string{"admin", "member"}
	}
	for _, name := range names {
		var data []byte
		e := tx.QueryRow("SELECT data FROM users WHERE name=?", name).Scan(&data)
		if e == sql.ErrNoRows && len(names) > 1 {
			continue
		}
		if e == sql.ErrNoRows {
			return out, errors.New("access denied")
		}
		var u Account
		if e != nil || json.Unmarshal(data, &u) != nil {
			return out, internal
		}
		if actor != name && !(actor == "admin" && u.Delegate) {
			if len(names) > 1 {
				continue
			}
			return out, errors.New("access denied")
		}
		s.attach(tx, &u)
		err := s.command(&u, actor, c, &out)
		if !c.DryRun {
			data, e = json.Marshal(u)
			if e != nil {
				return out, internal
			}
			if _, e = tx.Exec("UPDATE users SET data=? WHERE name=?", data, name); e != nil {
				return out, internal
			}
			if audited(c.Op) {
				id := ""
				if u.Queue[c.ID] != nil {
					id = c.ID
				}
				if _, e = tx.Exec("INSERT INTO audit VALUES(unixepoch(),?,?,?,?,?)", actor, name, c.Op, id, err == nil); e != nil {
					return out, internal
				}
			}
		}
		if err != nil {
			return out, err
		}
	}
	return out, nil
}
func (s *Server) attach(tx *sql.Tx, u *Account) {
	u.tx = tx
	if s.local != nil {
		if u.Hashes == nil {
			u.Hashes = map[string]string{}
		}
		u.remote = s.local.Destination(u.User, &u.Uploads, u.Hashes)
	}
	s.prepare(u)
}
func audited(op string) bool {
	switch op {
	case "personal", "import", "rescore", "thresholds", "queue", "cancel", "connect", "disconnect", "config", "sync", "approve", "dismiss", "retry", "label", "pause", "resume", "reconcile":
		return true
	}
	return false
}

// Tick runs in the same serialization boundary as manual commands. A crash
// rolls back the small fixture scan, so there is no lease to recover.
func (s *Server) Tick(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range []string{"admin", "member"} {
		if e := s.tickUser(name, now); e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) tickUser(name string, now time.Time) error {
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var b []byte
	e = tx.QueryRow("SELECT data FROM users WHERE name=?", name).Scan(&b)
	if e == sql.ErrNoRows {
		return nil
	}
	var u Account
	if e != nil || json.Unmarshal(b, &u) != nil {
		return internal
	}
	if u.Paused {
		return nil
	}
	before, _ := json.Marshal(u)
	s.attach(tx, &u)
	if e := u.work(now); e != nil {
		return e
	}
	if u.X {
		u.reconcile()
	}
	if u.X && u.Poll && now.Sub(u.LastSync) >= time.Hour {
		if e = u.discover(&u.Feed, s.model); e != nil {
			return e
		}
	}
	b, e = json.Marshal(u)
	if e != nil {
		return e
	}
	if string(b) == string(before) {
		return nil
	}
	if _, e = tx.Exec("UPDATE users SET data=? WHERE name=?", b, name); e != nil {
		return e
	}
	return tx.Commit()
}
