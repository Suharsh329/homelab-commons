package lock

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suharsh329/homelab-commons/sqlitekit"
)

type page struct {
	t      *testing.T
	lock   *Lock
	h      http.Handler
	now    time.Time
	cookie *http.Cookie
}

func newPage(t *testing.T) *page {
	t.Helper()
	was := iterations
	iterations = 1000
	t.Cleanup(func() { iterations = was })
	db, err := sqlitekit.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Setup(db); err != nil {
		t.Fatal(err)
	}
	p := &page{t: t, now: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	p.lock = New(db, "diary", "service-token", func() time.Time { return p.now })
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("served " + r.URL.Path)) })
	p.h = p.lock.Handler(mux)
	return p
}

func (p *page) do(method, path, body string, edit ...func(*http.Request)) *httptest.ResponseRecorder {
	p.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if p.cookie != nil {
		r.AddCookie(p.cookie)
	}
	for _, e := range edit {
		e(r)
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		p.cookie = c
		if c.MaxAge < 0 {
			p.cookie = nil
		}
	}
	return w
}

func (p *page) want(w *httptest.ResponseRecorder, code int, has string) {
	p.t.Helper()
	if w.Code != code || !strings.Contains(w.Body.String(), has) {
		p.t.Fatalf("got %d %s, want %d with %q", w.Code, w.Body, code, has)
	}
}

func (p *page) set(password string) {
	p.t.Helper()
	p.want(p.do("POST", "/api/lock/password", `{"password":"`+password+`"}`), 200, `"open"`)
}

func TestNothingIsServedBeforeThePassword(t *testing.T) {
	p := newPage(t)
	p.want(p.do("GET", "/api/lock", ""), 200, `"new"`)
	p.want(p.do("GET", "/api/entries", ""), 401, `"locked"`)
	p.want(p.do("POST", "/api/lock/password", `{"password":"short"}`), 422, "at least 8")
	p.set("correct horse")
	p.want(p.do("GET", "/api/entries", ""), 200, "served")

	other := *p // another browser
	other.cookie = nil
	other.want(other.do("GET", "/api/lock", ""), 200, `"locked"`)
	for _, path := range []string{"/api/entries", "/api/", "/api", "/%61pi/entries", "/API/entries"} {
		if w := other.do("GET", path, ""); w.Code != 401 {
			t.Errorf("%s = %d %s", path, w.Code, w.Body)
		}
	}
	// The page itself and the health check hold nothing private.
	other.want(other.do("GET", "/", ""), 200, "served")
	other.want(other.do("GET", "/health", ""), 200, "served")
	// A set password can't be replaced by whoever opens the page.
	other.want(other.do("POST", "/api/lock/password", `{"password":"another one"}`), 409, "already")
	other.want(other.do("POST", "/api/lock/open", `{"password":"wrong one"}`), 401, "isn't the password")
	other.want(other.do("POST", "/api/lock/open", `{"password":"correct horse"}`), 200, `"open"`)
	other.want(other.do("GET", "/api/entries", ""), 200, "served")
}

func TestServicesUseTheirToken(t *testing.T) {
	p := newPage(t)
	with := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}
	p.want(p.do("GET", "/api/entries", "", with("service-token")), 200, "served")
	p.want(p.do("GET", "/api/entries", "", with("wrong")), 401, "locked")
	p.lock.token = ""
	p.want(p.do("GET", "/api/entries", "", with("")), 401, "locked")
}

func TestLocksAgain(t *testing.T) {
	p := newPage(t)
	p.set("correct horse")
	for range 4 { // in use the whole time
		p.now = p.now.Add(Idle - time.Minute)
		p.want(p.do("GET", "/api/entries", ""), 200, "served")
	}
	p.now = p.now.Add(Idle + time.Minute)
	p.want(p.do("GET", "/api/entries", ""), 401, "locked")

	p.want(p.do("POST", "/api/lock/open", `{"password":"correct horse"}`), 200, "open")
	kept := *p.cookie
	p.want(p.do("POST", "/api/lock/close", ""), 200, `"locked"`)
	p.cookie = &kept
	p.want(p.do("GET", "/api/entries", ""), 401, "locked")
}

func TestGuessingIsSlowedDown(t *testing.T) {
	p := newPage(t)
	p.set("correct horse")
	p.cookie = nil
	for range freeTries {
		p.want(p.do("POST", "/api/lock/open", `{"password":"guess guess"}`), 401, "isn't")
	}
	p.want(p.do("POST", "/api/lock/open", `{"password":"correct horse"}`), 429, "30 seconds")
	p.now = p.now.Add(31 * time.Second)
	p.want(p.do("POST", "/api/lock/open", `{"password":"guess guess"}`), 401, "isn't")
	p.want(p.do("POST", "/api/lock/open", `{"password":"correct horse"}`), 429, "1 minute")
	p.now = p.now.Add(61 * time.Second)
	p.want(p.do("POST", "/api/lock/open", `{"password":"correct horse"}`), 200, "open")
}

func TestCookieAndStorage(t *testing.T) {
	p := newPage(t)
	w := p.do("POST", "/api/lock/password", `{"password":"correct horse"}`, func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	c := w.Result().Cookies()[0]
	if c.Name != "diary_session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("cookie = %+v", c)
	}
	var stored string
	if err := p.lock.db.QueryRow(`SELECT (SELECT hash FROM lock_password) || (SELECT id FROM lock_sessions)`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "correct horse") || strings.Contains(stored, c.Value) {
		t.Error("the password or the session is kept readable")
	}
}

func TestReset(t *testing.T) {
	p := newPage(t)
	p.set("correct horse")
	if err := Reset(p.lock.db); err != nil {
		t.Fatal(err)
	}
	p.want(p.do("GET", "/api/entries", ""), 401, "locked")
	p.want(p.do("GET", "/api/lock", ""), 200, `"new"`)
	p.set("battery staple")
}
