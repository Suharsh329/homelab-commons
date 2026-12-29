package mcpkit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suharsh329/homelab-commons/mcpkit/mcptest"
)

type noteIn struct {
	Text  string   `json:"text" jsonschema:"What it says"`
	Tags  []string `json:"tags,omitempty"`
	Links []link   `json:"links,omitempty"`
}

type link struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

type editNote struct {
	ID int `json:"id"`
	noteIn
}

type search struct {
	Q     string `json:"q"`
	Limit int    `json:"limit,omitempty"`
}

type byDay struct {
	Day string `json:"day"`
}

type byID struct {
	ID int `json:"id"`
}

// seen is what the API was sent.
type seen struct{ method, uri, body, ctype string }

func setup(t *testing.T, key string) (*httptest.Server, *seen) {
	t.Helper()
	got := &seen{}
	mux := http.NewServeMux()
	answer := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			*got = seen{r.Method, r.URL.RequestURI(), string(b), r.Header.Get("Content-Type")}
			w.WriteHeader(status)
			io.WriteString(w, body)
		}
	}
	mux.HandleFunc("GET /api/notes", answer(200, `[{"id":1,"text":"a","secret":"b"}]`))
	mux.HandleFunc("POST /api/notes", answer(201, `{"id":2}`))
	mux.HandleFunc("PUT /api/notes/{id}", answer(422, `{"error":"text: say something"}`))
	mux.HandleFunc("DELETE /api/notes/{id}", answer(204, ``))
	mux.HandleFunc("GET /api/days/{day}/notes", answer(200, `[]`))
	mux.Handle("/mcp", Handler(mux, Server{Name: "notes", About: "Made-up notes.", Key: key, Tools: []Tool{
		{Name: "find_notes", About: "Find notes.", Route: "GET /api/notes", In: search{}, Out: func(v any) any {
			for _, n := range v.([]any) {
				delete(n.(map[string]any), "secret")
			}
			return v
		}},
		{Name: "add_note", About: "Add a note.", Route: "POST /api/notes", In: noteIn{}},
		{Name: "edit_note", About: "Change a note.", Route: "PUT /api/notes/{id}", In: editNote{}},
		{Name: "delete_note", About: "Delete a note.", Route: "DELETE /api/notes/{id}", In: byID{}},
		{Name: "day_notes", About: "One day's notes.", Route: "GET /api/days/{day}/notes", In: byDay{}},
	}}))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, got
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func connect(srv *httptest.Server, key string) (*mcp.ClientSession, error) {
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(key)}, MaxRetries: -1,
	}, nil)
}

func call(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestToolsCallTheAPI(t *testing.T) {
	srv, got := setup(t, "k")
	s, err := connect(srv, "k")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, c := range []struct {
		tool  string
		args  map[string]any
		want  seen
		reply string
		bad   bool
	}{
		{"find_notes", map[string]any{"q": "a b&c", "limit": 5}, seen{"GET", "/api/notes?limit=5&q=a+b%26c", "", ""}, `[{"id":1,"text":"a"}]`, false},
		{"add_note", map[string]any{"text": "hi", "tags": []string{"x"}}, seen{"POST", "/api/notes", `{"tags":["x"],"text":"hi"}`, "application/json"}, `{"id":2}`, false},
		{"edit_note", map[string]any{"id": 7, "text": ""}, seen{"PUT", "/api/notes/7", `{"text":""}`, "application/json"}, "text: say something", true},
		{"delete_note", map[string]any{"id": 7}, seen{"DELETE", "/api/notes/7", "", ""}, "Done.", false},
	} {
		reply, bad := call(t, s, c.tool, c.args)
		if *got != c.want || reply != c.reply || bad != c.bad {
			t.Errorf("%s sent %+v and said %q (error %v), want %+v, %q (%v)", c.tool, *got, reply, bad, c.want, c.reply, c.bad)
		}
	}
}

func TestBadArgumentsNeverReachTheAPI(t *testing.T) {
	srv, got := setup(t, "k")
	s, err := connect(srv, "k")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for name, args := range map[string]map[string]any{
		"add_note":    {"txt": "a typo"},
		"delete_note": {},
		"edit_note":   {"id": "../../x", "text": "a"},
		"day_notes":   {"day": ".."},
	} {
		if reply, bad := call(t, s, name, args); !bad {
			t.Errorf("%s(%v) = %q, want an error", name, args, reply)
		}
	}
	if *got != (seen{}) {
		t.Errorf("the API was sent %+v", *got)
	}
}

func TestARefusalNamesTheFields(t *testing.T) {
	srv, _ := setup(t, "k")
	s, err := connect(srv, "k")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, bad := call(t, s, "add_note", map[string]any{"text": "a", "links": []map[string]any{{"href": "x"}}})
	if want := `arguments: unexpected additional properties ["href"]. They are: text, tags?, links? [{url, title?}]`; !bad || got != want {
		t.Errorf("said %q, want %q", got, want)
	}
	got, _ = call(t, s, "add_note", nil)
	if !strings.Contains(got, `missing properties: ["text"]. They are: text,`) {
		t.Errorf("said %q", got)
	}
}

func TestToolsSayWhatTheyDo(t *testing.T) {
	srv, _ := setup(t, "k")
	s, err := connect(srv, "k")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.InitializeResult().Instructions; got != "Made-up notes." {
		t.Errorf("instructions = %q", got)
	}
	res, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, tl := range res.Tools {
		a := tl.Annotations
		switch {
		case a.ReadOnlyHint:
			kinds[tl.Name] = "reads"
		case *a.DestructiveHint:
			kinds[tl.Name] = "replaces"
		default:
			kinds[tl.Name] = "adds"
		}
		if tl.Name == "add_note" {
			b, _ := json.Marshal(tl.InputSchema)
			if !strings.Contains(string(b), "What it says") || !strings.Contains(string(b), `"required":["text"]`) {
				t.Errorf("schema = %s", b)
			}
		}
	}
	want := map[string]string{"find_notes": "reads", "add_note": "adds", "edit_note": "replaces", "delete_note": "replaces", "day_notes": "reads"}
	for k, v := range want {
		if kinds[k] != v {
			t.Errorf("%s %s, want %s", k, kinds[k], v)
		}
	}
}

func TestTheTestClient(t *testing.T) {
	srv, _ := setup(t, "k")
	c, err := mcptest.Connect(t, srv.Config.Handler, "k")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Must("find_notes", map[string]any{"q": "a"}); got != `[{"id":1,"text":"a"}]` {
		t.Errorf("find_notes = %s", got)
	}
	if text, refused := c.Call("edit_note", map[string]any{"id": 7, "text": ""}); !refused || text != "text: say something" {
		t.Errorf("edit_note = %q, refused %v", text, refused)
	}
	if c.Tools()["add_note"] == nil {
		t.Error("add_note isn't listed")
	}
}

func TestNeedsTheKey(t *testing.T) {
	srv, _ := setup(t, "k")
	if _, err := connect(srv, "wrong"); err == nil {
		t.Error("a wrong key connected")
	}
	off, _ := setup(t, "")
	if _, err := connect(off, ""); err == nil {
		t.Error("connected with no key set")
	}
}

func TestAToolForAMissingRouteFailsAtOnce(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", func(http.ResponseWriter, *http.Request) {})
	Handler(mux, Server{Name: "x", Tools: []Tool{{Name: "gone", Route: "GET /api/gone"}}})
}
