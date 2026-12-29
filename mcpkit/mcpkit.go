// Package mcpkit serves an app's own HTTP API as MCP tools, so an AI client can
// use the app under the same rules as its pages. A tool is a line in a table: a
// name, what it does, and the route it calls.
package mcpkit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Suharsh329/homelab-commons/httpkit"
)

// Server is one app's tools.
type Server struct {
	Name  string
	About string // what the app holds and anything a client must know first
	Key   string // the bearer key clients send; empty refuses everyone
	Tools []Tool
}

// Tool is one API route offered to a client.
type Tool struct {
	Name  string
	About string
	// Route is the pattern as registered, such as "PATCH /api/notes/{id}".
	Route string
	// In is a struct whose fields are the arguments: json tags name them,
	// omitempty makes them optional, jsonschema tags describe them. Those named
	// in the route go in the path; the rest are the query of a GET or DELETE,
	// and the JSON body of anything else. Nil takes no arguments.
	In any
	// Out trims the decoded reply, when the route returns more than is useful.
	Out func(any) any
}

// Handler serves s's tools over streamable HTTP. Calls go straight to mux, so
// anything wrapped around it, such as a browser lock, doesn't apply: the key is
// what guards them. It panics if a tool names a route mux doesn't have.
func Handler(mux *http.ServeMux, s Server) http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: s.Name, Version: "1"}, &mcp.ServerOptions{Instructions: s.About})
	for _, t := range s.Tools {
		add(server, mux, t)
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return httpkit.BearerAuth(s.Key)(h)
}

var inPath = regexp.MustCompile(`\{(\w+)\}`)

func add(server *mcp.Server, mux *http.ServeMux, t Tool) {
	method, path, _ := strings.Cut(t.Route, " ")
	probe, err := http.NewRequest(method, inPath.ReplaceAllString(path, "1"), nil)
	if err != nil {
		panic(fmt.Sprintf("mcpkit: %s: %v", t.Name, err))
	}
	if _, pattern := mux.Handler(probe); pattern != t.Route {
		panic(fmt.Sprintf("mcpkit: %s: no route %q", t.Name, t.Route))
	}
	if t.In == nil {
		t.In = struct{}{}
	}
	schema, err := jsonschema.ForType(reflect.TypeOf(t.In), nil)
	if err != nil {
		panic(fmt.Sprintf("mcpkit: %s: %v", t.Name, err))
	}
	rules, err := schema.Resolve(nil)
	if err != nil {
		panic(fmt.Sprintf("mcpkit: %s: %v", t.Name, err))
	}
	replaces := method != http.MethodGet && method != http.MethodPost
	closed := false
	server.AddTool(&mcp.Tool{
		Name: t.Name, Description: t.About, InputSchema: schema,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: method == http.MethodGet, DestructiveHint: &replaces, OpenWorldHint: &closed},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := map[string]any{}
		if raw := req.Params.Arguments; len(raw) > 0 {
			d := json.NewDecoder(bytes.NewReader(raw))
			d.UseNumber() // whole numbers stay as they were written
			if err := d.Decode(&args); err != nil {
				return say("arguments: "+err.Error(), true), nil
			}
			var plain map[string]any
			if err := json.Unmarshal(raw, &plain); err != nil {
				return say("arguments: "+err.Error(), true), nil
			}
			if err := rules.Validate(plain); err != nil {
				return say(wrong(err, schema), true), nil
			}
		} else if err := rules.Validate(args); err != nil {
			return say(wrong(err, schema), true), nil
		}
		r, err := request(ctx, method, path, args)
		if err != nil {
			return nil, err
		}
		w := &recorder{header: http.Header{}, status: http.StatusOK}
		mux.ServeHTTP(w, r)
		return reply(w, t.Out), nil
	})
}

// wrong says what was wrong with the arguments and which ones there are, so a
// client that guessed a name can put it right.
func wrong(err error, schema *jsonschema.Schema) string {
	why := err.Error()
	if i := strings.LastIndex(why, "validating /"); i >= 0 {
		_, why, _ = strings.Cut(why[i:], ": ")
	}
	return "arguments: " + strings.TrimPrefix(why, "validating root: ") + ". They are: " + outline(schema)
}

// outline lists a schema's fields, those that can be left out with a question
// mark, and the fields of a list or a part in braces.
func outline(s *jsonschema.Schema) string {
	if len(s.Properties) == 0 {
		return "none"
	}
	names := s.PropertyOrder
	if len(names) == 0 {
		names = slices.Sorted(maps.Keys(s.Properties))
	}
	fields := make([]string, len(names))
	for i, name := range names {
		field := s.Properties[name]
		if !slices.Contains(s.Required, name) {
			name += "?"
		}
		switch {
		case field.Items != nil && len(field.Items.Properties) > 0:
			name += " [{" + outline(field.Items) + "}]"
		case len(field.Properties) > 0:
			name += " {" + outline(field) + "}"
		}
		fields[i] = name
	}
	return strings.Join(fields, ", ")
}

// request turns a tool call into the API request it stands for.
func request(ctx context.Context, method, path string, args map[string]any) (*http.Request, error) {
	path = inPath.ReplaceAllStringFunc(path, func(m string) string {
		name := m[1 : len(m)-1]
		v := fmt.Sprint(args[name])
		delete(args, name)
		return url.PathEscape(v)
	})
	if method == http.MethodGet || method == http.MethodDelete {
		q := url.Values{}
		for k, v := range args {
			if v != nil {
				q.Set(k, fmt.Sprint(v))
			}
		}
		if len(q) > 0 {
			path += "?" + q.Encode()
		}
		return http.NewRequestWithContext(ctx, method, path, http.NoBody)
	}
	body, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
	if err == nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r, err
}

// reply gives the API's answer: its JSON, or the message of its error.
func reply(w *recorder, trim func(any) any) *mcp.CallToolResult {
	text := strings.TrimSpace(w.body.String())
	if w.status >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(w.body.Bytes(), &e) == nil && e.Error != "" {
			text = e.Error
		} else if w.status < 400 {
			text = "not found" // the mux tidying a path that isn't one
		}
		return say(text, true)
	}
	if text == "" {
		return say("Done.", false)
	}
	if trim != nil {
		d := json.NewDecoder(&w.body)
		d.UseNumber()
		var v any
		if d.Decode(&v) == nil {
			if b, err := json.Marshal(trim(v)); err == nil {
				text = string(b)
			}
		}
	}
	return say(text, false)
}

func say(text string, bad bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: bad}
}

// recorder keeps a response instead of sending it.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *recorder) Header() http.Header         { return w.header }
func (w *recorder) WriteHeader(status int)      { w.status = status }
func (w *recorder) Write(b []byte) (int, error) { return w.body.Write(b) }
