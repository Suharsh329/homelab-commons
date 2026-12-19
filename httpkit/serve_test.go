package httpkit_test

import (
	"context"
	"database/sql"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Suharsh329/homelab-commons/httpkit"
	"github.com/Suharsh329/homelab-commons/sqlitekit"
)

func TestServeSPAFS(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":    {Data: []byte("<html>app</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	h := httpkit.ServeSPAFS(fsys)

	cases := []struct {
		path, wantBody string
		wantStatus     int
	}{
		{"/", "<html>app</html>", 200},
		{"/assets/app.js", "console.log(1)", 200},
		{"/sessions/42", "<html>app</html>", 200}, // client-side route
		{"/assets/missing.js", "", 404},           // a missing file is not the app
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", c.path, nil))
		if rec.Code != c.wantStatus {
			t.Errorf("%s: status = %d, want %d", c.path, rec.Code, c.wantStatus)
		}
		if c.wantBody != "" && !strings.Contains(rec.Body.String(), c.wantBody) {
			t.Errorf("%s: body = %q, want %q", c.path, rec.Body.String(), c.wantBody)
		}
	}
}

func TestLogging_KeepsFlusher(t *testing.T) {
	h := httpkit.Logging(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush through Logging: %v", err)
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}

func TestHealth(t *testing.T) {
	db, err := sqlitekit.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	httpkit.Health(db).ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != 200 {
		t.Errorf("healthy status = %d, want 200", rec.Code)
	}

	db.Close()
	rec = httptest.NewRecorder()
	httpkit.Health(db).ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("closed db status = %d, want 503", rec.Code)
	}

	rec = httptest.NewRecorder()
	httpkit.Health((*sql.DB)(nil)).ServeHTTP(rec, httptest.NewRequest("GET", "/health", nil))
	if rec.Code != 200 {
		t.Errorf("no db status = %d, want 200", rec.Code)
	}
}

func TestListenAndServe_StopsOnCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- httpkit.ListenAndServe(ctx, addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, "hi")
		}))
	}()

	var resp *http.Response
	for i := 0; i < 50; i++ {
		resp, err = http.Get("http://" + addr)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("server never came up: %v", err)
	}
	resp.Body.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("ListenAndServe returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}
