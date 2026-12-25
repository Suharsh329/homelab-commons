// Package lock puts a single-user web app behind one password. The user
// chooses it on the first visit. The app's page stays open to load; everything
// under /api needs an unlocked browser or the service token.
//
//	GET  /api/lock                       {"state": "new" | "locked" | "open"}
//	POST /api/lock/password {"password"} chooses the password, once
//	POST /api/lock/open     {"password"}
//	POST /api/lock/close
package lock

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Suharsh329/homelab-commons/httpkit"
)

// Idle is how long a browser stays unlocked without being used.
const Idle = 30 * time.Minute

const (
	minChars  = 8
	maxBytes  = 1024
	freeTries = 5 // wrong passwords before each further one costs a wait
	firstWait = 30 * time.Second
	maxWait   = 15 * time.Minute
)

// iterations is OWASP's figure for PBKDF2 with SHA-256. Kept with each hash,
// so raising it leaves old passwords working.
var iterations = 600_000

// Setup creates the lock's tables.
func Setup(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS lock_password (
		id         INTEGER PRIMARY KEY CHECK (id = 1),
		hash       TEXT NOT NULL,
		salt       TEXT NOT NULL,
		iterations INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS lock_sessions (
		id        TEXT PRIMARY KEY, -- hash of the cookie
		last_seen INTEGER NOT NULL
	);`)
	return err
}

// Reset forgets the password and locks every browser. The next visit chooses a
// new password.
func Reset(db *sql.DB) error {
	_, err := db.Exec(`DELETE FROM lock_sessions; DELETE FROM lock_password;`)
	return err
}

type Lock struct {
	db     *sql.DB
	cookie string
	token  string
	now    func() time.Time

	mu    sync.Mutex // one try at a time, so the count holds
	wrong int
	until time.Time
}

// New returns a lock. name tells apps on one host apart: browsers share
// cookies between ports. token is what other services send as a bearer token.
func New(db *sql.DB, name, token string, now func() time.Time) *Lock {
	return &Lock{db: db, cookie: name + "_session", token: token, now: now}
}

// Handler serves the lock's own routes and guards the rest of /api.
func (l *Lock) Handler(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/lock", l.getState)
	mux.HandleFunc("POST /api/lock/password", l.choose)
	mux.HandleFunc("POST /api/lock/open", l.open)
	mux.HandleFunc("POST /api/lock/close", l.close)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.ToLower(r.URL.Path)
		if path != "/api" && !strings.HasPrefix(path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		ok := l.isService(r)
		if !ok {
			var err error
			if ok, err = l.isOpen(r); err != nil {
				fail(w, err)
				return
			}
		}
		if !ok {
			httpkit.WriteError(w, http.StatusUnauthorized, "locked")
			return
		}
		next.ServeHTTP(w, r)
	})
	return mux
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("lock: %v", err)
	httpkit.WriteError(w, http.StatusInternalServerError, "internal error")
}

func (l *Lock) isService(r *http.Request) bool {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && l.token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(l.token)) == 1
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// isOpen says whether the browser is unlocked, and counts the request as use.
func (l *Lock) isOpen(r *http.Request) (bool, error) {
	c, err := r.Cookie(l.cookie)
	if err != nil {
		return false, nil
	}
	id, now := digest(c.Value), l.now()
	var seen int64
	err = l.db.QueryRowContext(r.Context(), `SELECT last_seen FROM lock_sessions WHERE id = ?`, id).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	idle := now.Sub(time.Unix(seen, 0))
	if idle > Idle {
		_, err := l.db.ExecContext(r.Context(), `DELETE FROM lock_sessions WHERE id = ?`, id)
		return false, err
	}
	if idle >= time.Minute { // a write a minute is enough
		_, err = l.db.ExecContext(r.Context(), `UPDATE lock_sessions SET last_seen = ? WHERE id = ?`, now.Unix(), id)
	}
	return err == nil, err
}

type saved struct {
	hash, salt string
	iterations int
}

// password returns the stored password, or nil before one is chosen.
func (l *Lock) password(r *http.Request) (*saved, error) {
	var s saved
	err := l.db.QueryRowContext(r.Context(), `SELECT hash, salt, iterations FROM lock_password`).Scan(&s.hash, &s.salt, &s.iterations)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &s, nil
}

func (l *Lock) getState(w http.ResponseWriter, r *http.Request) {
	state := "open"
	ok, err := l.isOpen(r)
	if err == nil && !ok {
		var s *saved
		s, err = l.password(r)
		state = "locked"
		if s == nil {
			state = "new"
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeState(w, state)
}

func writeState(w http.ResponseWriter, state string) {
	w.Header().Set("Cache-Control", "no-store")
	httpkit.WriteJSON(w, http.StatusOK, map[string]string{"state": state})
}

func readPassword(w http.ResponseWriter, r *http.Request) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 8*maxBytes)
	in, err := httpkit.ReadJSON[struct {
		Password string `json:"password"`
	}](r)
	if err != nil || len(in.Password) > maxBytes {
		httpkit.WriteError(w, http.StatusBadRequest, "send a password of at most 1024 bytes")
		return "", false
	}
	return in.Password, true
}

func derive(password string, s saved) (string, error) {
	key, err := pbkdf2.Key(sha256.New, password, []byte(s.salt), s.iterations, 32)
	return hex.EncodeToString(key), err
}

func (l *Lock) choose(w http.ResponseWriter, r *http.Request) {
	password, ok := readPassword(w, r)
	if !ok {
		return
	}
	if utf8.RuneCountInString(password) < minChars {
		httpkit.WriteError(w, http.StatusUnprocessableEntity, fmt.Sprintf("Use at least %d characters.", minChars))
		return
	}
	if old, err := l.password(r); err != nil {
		fail(w, err)
		return
	} else if old != nil {
		httpkit.WriteError(w, http.StatusConflict, "A password is already set.")
		return
	}
	s := saved{salt: rand.Text(), iterations: iterations}
	hash, err := derive(password, s)
	if err != nil {
		fail(w, err)
		return
	}
	res, err := l.db.ExecContext(r.Context(), `INSERT INTO lock_password (id, hash, salt, iterations) VALUES (1, ?, ?, ?) ON CONFLICT DO NOTHING`, hash, s.salt, s.iterations)
	if err != nil {
		fail(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpkit.WriteError(w, http.StatusConflict, "A password is already set.")
		return
	}
	l.unlock(w, r)
}

func (l *Lock) open(w http.ResponseWriter, r *http.Request) {
	password, ok := readPassword(w, r)
	if !ok {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if left := l.until.Sub(l.now()); left > 0 {
		httpkit.WriteError(w, http.StatusTooManyRequests, "Too many tries. Wait "+wait(left)+".")
		return
	}
	s, err := l.password(r)
	if err != nil {
		fail(w, err)
		return
	}
	if s == nil {
		httpkit.WriteError(w, http.StatusConflict, "No password is set yet.")
		return
	}
	hash, err := derive(password, *s)
	if err != nil {
		fail(w, err)
		return
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(s.hash)) != 1 {
		l.wrong++
		if n := l.wrong - freeTries; n >= 0 {
			l.until = l.now().Add(min(firstWait<<min(n, 10), maxWait))
		}
		httpkit.WriteError(w, http.StatusUnauthorized, "That isn't the password.")
		return
	}
	l.wrong, l.until = 0, time.Time{}
	l.unlock(w, r)
}

func wait(d time.Duration) string {
	if s := int(d.Round(time.Second).Seconds()); s < 60 {
		return fmt.Sprintf("%d seconds", max(s, 1))
	}
	if m := int(d.Round(time.Minute).Minutes()); m > 1 {
		return fmt.Sprintf("%d minutes", m)
	}
	return "1 minute"
}

// Unlock starts a session and returns its cookie, clearing out ended ones.
func (l *Lock) Unlock(ctx context.Context) (*http.Cookie, error) {
	id, now := rand.Text(), l.now()
	if _, err := l.db.ExecContext(ctx, `DELETE FROM lock_sessions WHERE last_seen < ?`, now.Add(-Idle).Unix()); err != nil {
		return nil, err
	}
	if _, err := l.db.ExecContext(ctx, `INSERT INTO lock_sessions (id, last_seen) VALUES (?, ?)`, digest(id), now.Unix()); err != nil {
		return nil, err
	}
	return l.newCookie(id, 0), nil
}

func (l *Lock) unlock(w http.ResponseWriter, r *http.Request) {
	c, err := l.Unlock(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	setCookie(w, r, c)
	writeState(w, "open")
}

func (l *Lock) close(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(l.cookie); err == nil {
		if _, err := l.db.ExecContext(r.Context(), `DELETE FROM lock_sessions WHERE id = ?`, digest(c.Value)); err != nil {
			fail(w, err)
			return
		}
	}
	setCookie(w, r, l.newCookie("", -1))
	writeState(w, "locked")
}

// newCookie leaves out an expiry, so the cookie goes when the browser quits.
func (l *Lock) newCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: l.cookie, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteStrictMode}
}

func setCookie(w http.ResponseWriter, r *http.Request, c *http.Cookie) {
	c.Secure = r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, c)
}
