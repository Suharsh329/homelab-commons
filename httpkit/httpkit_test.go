package httpkit_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Suharsh329/homelab-commons/httpkit"
)

// --- JSON Helpers ---

func TestReadJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}

	body := `{"name":"alice","age":30}`
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	got, err := httpkit.ReadJSON[payload](req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Name != "alice" || got.Age != 30 {
		t.Errorf("got %+v, want {Name:alice Age:30}", got)
	}
}

func TestReadJSON_InvalidJSON(t *testing.T) {
	type payload struct{ Name string }

	req := httptest.NewRequest("POST", "/", strings.NewReader("not json"))
	req.Header.Set("Content-Type", "application/json")

	_, err := httpkit.ReadJSON[payload](req)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	data := map[string]string{"hello": "world"}

	httpkit.WriteJSON(w, http.StatusOK, data)

	resp := w.Result()
	if resp.StatusCode != 200 {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var got map[string]string
	json.NewDecoder(resp.Body).Decode(&got)
	if got["hello"] != "world" {
		t.Errorf("body = %v, want {hello: world}", got)
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()
	httpkit.WriteError(w, http.StatusBadRequest, "bad input")

	resp := w.Result()
	if resp.StatusCode != 400 {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}

	var got map[string]string
	json.NewDecoder(resp.Body).Decode(&got)
	if got["error"] != "bad input" {
		t.Errorf("error = %q, want %q", got["error"], "bad input")
	}
}

// --- Request ID Middleware ---

func TestRequestID(t *testing.T) {
	var capturedID string
	handler := httpkit.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = httpkit.GetRequestID(r.Context())
		w.WriteHeader(200)
	}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(w, req)

	if capturedID == "" {
		t.Fatal("request ID not set in context")
	}
	if got := w.Header().Get("X-Request-ID"); got != capturedID {
		t.Errorf("X-Request-ID header = %q, want %q", got, capturedID)
	}
}

func TestRequestID_ExistingHeader(t *testing.T) {
	var capturedID string
	handler := httpkit.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = httpkit.GetRequestID(r.Context())
		w.WriteHeader(200)
	}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Request-ID", "existing-id")
	handler.ServeHTTP(w, req)

	if capturedID != "existing-id" {
		t.Errorf("request ID = %q, want %q", capturedID, "existing-id")
	}
}

// --- Recovery Middleware ---

func TestRecovery(t *testing.T) {
	handler := httpkit.Recovery(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("test panic")
	}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
}

// --- CORS Middleware ---

func TestCORS_Preflight(t *testing.T) {
	handler := httpkit.CORS(httpkit.CORSConfig{
		AllowedOrigins: []string{"http://localhost:3000"},
		AllowedMethods: []string{"GET", "POST"},
		AllowedHeaders: []string{"Content-Type"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("OPTIONS", "/", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("preflight status = %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Errorf("Allow-Origin = %q, want http://localhost:3000", got)
	}
}

func TestCORS_ActualRequest(t *testing.T) {
	handler := httpkit.CORS(httpkit.CORSConfig{
		AllowedOrigins: []string{"*"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://example.com")
	handler.ServeHTTP(w, req)

	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Allow-Origin = %q, want *", got)
	}
}

func TestCORS_DisallowedOrigin(t *testing.T) {
	handler := httpkit.CORS(httpkit.CORSConfig{
		AllowedOrigins: []string{"http://allowed.com"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Origin", "http://evil.com")
	handler.ServeHTTP(w, req)

	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Allow-Origin = %q, want empty for disallowed origin", got)
	}
}

// --- Logging Middleware ---

func TestLogging_SetsRequestIDInResponse(t *testing.T) {
	// Just verify the chain works without panicking
	handler := httpkit.RequestID(
		httpkit.Logging(nil)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(200)
			}),
		),
	)

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	handler.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

// --- SPA Serving ---

func TestServeSPA(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "index.html", "<html>app</html>")
	writeFile(t, dir, "static/main.js", "console.log('hi')")

	handler := httpkit.ServeSPA(dir)
	ts := httptest.NewServer(handler)
	defer ts.Close()

	// Existing file
	resp, err := http.Get(ts.URL + "/static/main.js")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "console.log('hi')" {
		t.Errorf("main.js body = %q", string(body))
	}

	// Unknown path falls back to index.html
	resp, err = http.Get(ts.URL + "/some/client/route")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "<html>app</html>" {
		t.Errorf("fallback body = %q, want index.html content", string(body))
	}
}

func writeFile(t *testing.T, base, name, content string) {
	t.Helper()
	path := base + "/" + name
	dir := path[:strings.LastIndex(path, "/")]
	if err := mkdirAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := writeFileBytes(path, []byte(content)); err != nil {
		t.Fatal(err)
	}
}

func mkdirAll(path string) error {
	return mkdirAllOS(path)
}

func writeFileBytes(path string, data []byte) error {
	return writeFileBytesOS(path, data)
}
