package aiclient_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Suharsh329/homelab-commons/aiclient"
)

// --- Ollama Client Tests ---

func TestOllama_Complete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			t.Errorf("path = %q, want /api/generate", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"response":          "Hello from Ollama",
			"model":             "llama3",
			"prompt_eval_count": 10,
			"eval_count":        5,
		})
	}))
	defer srv.Close()

	client := aiclient.NewOllama(srv.URL, "llama3")
	resp, err := client.Complete(context.Background(), aiclient.CompletionRequest{
		UserMessage: "Hi",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Content != "Hello from Ollama" {
		t.Errorf("Content = %q, want %q", resp.Content, "Hello from Ollama")
	}
	if resp.Model != "llama3" {
		t.Errorf("Model = %q, want %q", resp.Model, "llama3")
	}
}

func TestOllama_Embed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embeddings" {
			t.Errorf("path = %q, want /api/embeddings", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"embedding": []float64{0.1, 0.2, 0.3},
		})
	}))
	defer srv.Close()

	client := aiclient.NewOllama(srv.URL, "llama3")
	vec, err := client.Embed(context.Background(), "test text")
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vec) != 3 {
		t.Fatalf("got %d dims, want 3", len(vec))
	}
}

func TestOllama_Available(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()

	client := aiclient.NewOllama(srv.URL, "llama3")
	if !client.Available(context.Background()) {
		t.Error("expected Available=true for running server")
	}

	srv.Close()
	if client.Available(context.Background()) {
		t.Error("expected Available=false for stopped server")
	}
}

// --- OpenAI-Compatible Client Tests ---

func TestOpenAI_Complete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}

		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)

		json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": "Hello from OpenAI"}},
			},
			"model": "gpt-4",
			"usage": map[string]int{
				"prompt_tokens":     15,
				"completion_tokens": 8,
				"total_tokens":      23,
			},
		})
	}))
	defer srv.Close()

	client := aiclient.NewOpenAI(srv.URL, "test-key", "gpt-4")
	resp, err := client.Complete(context.Background(), aiclient.CompletionRequest{
		SystemPrompt: "You are helpful",
		UserMessage:  "Hi",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Content != "Hello from OpenAI" {
		t.Errorf("Content = %q", resp.Content)
	}
	if resp.Usage.TotalTokens != 23 {
		t.Errorf("TotalTokens = %d, want 23", resp.Usage.TotalTokens)
	}
}

func TestOpenAI_Embed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"embedding": []float64{0.4, 0.5, 0.6}},
			},
		})
	}))
	defer srv.Close()

	client := aiclient.NewOpenAI(srv.URL, "key", "gpt-4")
	vec, err := client.Embed(context.Background(), "test")
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if len(vec) != 3 {
		t.Fatalf("got %d dims, want 3", len(vec))
	}
}

// --- Claude Client Tests ---

func TestClaude_Complete(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q, want /v1/messages", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "test-key" {
			t.Errorf("x-api-key = %q, want test-key", got)
		}
		if got := r.Header.Get("anthropic-version"); got != "2023-06-01" {
			t.Errorf("anthropic-version = %q", got)
		}

		json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]string{
				{"type": "text", "text": "Hello from Claude"},
			},
			"model": "claude-sonnet-4-20250514",
			"usage": map[string]int{
				"input_tokens":  10,
				"output_tokens": 5,
			},
		})
	}))
	defer srv.Close()

	client := aiclient.NewClaude(srv.URL, "test-key", "claude-sonnet-4-20250514")
	resp, err := client.Complete(context.Background(), aiclient.CompletionRequest{
		UserMessage: "Hi",
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Content != "Hello from Claude" {
		t.Errorf("Content = %q", resp.Content)
	}
}

// --- Router Tests ---

func TestRouter_AutoMode(t *testing.T) {
	unavailable := &mockClient{available: false}
	available := &mockClient{
		available: true,
		response:  &aiclient.CompletionResponse{Content: "from fallback", Model: "test"},
	}

	router := aiclient.NewRouter(aiclient.ModeAuto, unavailable, available)

	resp, err := router.Complete(context.Background(), aiclient.CompletionRequest{UserMessage: "hi"})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Content != "from fallback" {
		t.Errorf("Content = %q, want 'from fallback'", resp.Content)
	}
}

func TestRouter_NoAvailableProvider(t *testing.T) {
	router := aiclient.NewRouter(aiclient.ModeAuto, &mockClient{available: false})

	_, err := router.Complete(context.Background(), aiclient.CompletionRequest{UserMessage: "hi"})
	if err == nil {
		t.Fatal("expected error when no providers available")
	}
}

func TestRouter_Available(t *testing.T) {
	router := aiclient.NewRouter(aiclient.ModeAuto, &mockClient{available: true})
	if !router.Available(context.Background()) {
		t.Error("router should be available when at least one provider is")
	}

	router2 := aiclient.NewRouter(aiclient.ModeAuto, &mockClient{available: false})
	if router2.Available(context.Background()) {
		t.Error("router should not be available when no providers are")
	}
}

type mockClient struct {
	available bool
	response  *aiclient.CompletionResponse
	embedVec  []float32
}

func (m *mockClient) Complete(_ context.Context, _ aiclient.CompletionRequest) (*aiclient.CompletionResponse, error) {
	return m.response, nil
}

func (m *mockClient) Embed(_ context.Context, _ string) ([]float32, error) {
	return m.embedVec, nil
}

func (m *mockClient) Available(_ context.Context) bool {
	return m.available
}

func TestClaude_ErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
	}))
	defer srv.Close()

	c := aiclient.NewClaude(srv.URL, "bad", "claude-haiku-5-5")
	_, err := c.Complete(context.Background(), aiclient.CompletionRequest{UserMessage: "hi"})
	if err == nil || !strings.Contains(err.Error(), "invalid x-api-key") {
		t.Fatalf("err = %v, want one naming the API error", err)
	}
}
