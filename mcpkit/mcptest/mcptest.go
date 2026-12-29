// Package mcptest connects a real MCP client to an app in a test.
package mcptest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Client is a connection to an app's /mcp.
type Client struct {
	t *testing.T
	s *mcp.ClientSession
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// Connect opens the app's /mcp with key, or says why it can't.
func Connect(t *testing.T, app http.Handler, key string) (*Client, error) {
	t.Helper()
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(context.Background(), &mcp.StreamableClientTransport{
			Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(key)}, MaxRetries: -1,
		}, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { s.Close() })
	return &Client{t, s}, nil
}

// Call runs a tool and returns its text, and whether it was refused.
func (c *Client) Call(name string, args map[string]any) (text string, refused bool) {
	c.t.Helper()
	res, err := c.s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

// Must runs a tool that should work and returns its text.
func (c *Client) Must(name string, args map[string]any) string {
	c.t.Helper()
	text, refused := c.Call(name, args)
	if refused {
		c.t.Fatalf("%s: refused: %s", name, text)
	}
	return text
}

// Tools are the tools on offer, by name.
func (c *Client) Tools() map[string]*mcp.Tool {
	c.t.Helper()
	res, err := c.s.ListTools(context.Background(), nil)
	if err != nil {
		c.t.Fatal(err)
	}
	out := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}
