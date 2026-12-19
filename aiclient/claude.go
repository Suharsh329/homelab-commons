package aiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// ClaudeClient talks to the Anthropic Messages API.
type ClaudeClient struct {
	baseURL string
	apiKey  string
	model   string
	http    *http.Client
}

// NewClaude creates a client for the Anthropic Messages API.
// baseURL is typically "https://api.anthropic.com". Pass a custom URL for testing.
func NewClaude(baseURL, apiKey, model string) *ClaudeClient {
	return &ClaudeClient{baseURL: baseURL, apiKey: apiKey, model: model, http: &http.Client{}}
}

func (c *ClaudeClient) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	model := req.Model
	if model == "" {
		model = c.model
	}

	messages := []map[string]string{
		{"role": "user", "content": req.UserMessage},
	}

	payload := map[string]any{
		"model":      model,
		"messages":   messages,
		"max_tokens": 1024,
	}
	if req.SystemPrompt != "" {
		payload["system"] = req.SystemPrompt
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	if req.Temperature > 0 {
		payload["temperature"] = req.Temperature
	}

	body, _ := json.Marshal(payload)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", c.apiKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("aiclient: claude complete: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var apiErr struct {
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&apiErr)
		return nil, fmt.Errorf("aiclient: claude complete: status %d: %s %s",
			resp.StatusCode, apiErr.Error.Type, apiErr.Error.Message)
	}

	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Model string `json:"model"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("aiclient: claude decode: %w", err)
	}

	content := ""
	for _, block := range result.Content {
		if block.Type == "text" {
			content += block.Text
		}
	}

	return &CompletionResponse{
		Content: content,
		Model:   result.Model,
		Usage: TokenUsage{
			PromptTokens:     result.Usage.InputTokens,
			CompletionTokens: result.Usage.OutputTokens,
			TotalTokens:      result.Usage.InputTokens + result.Usage.OutputTokens,
		},
	}, nil
}

// Embed is not natively supported by Claude. Returns an error.
func (c *ClaudeClient) Embed(_ context.Context, _ string) ([]float32, error) {
	return nil, fmt.Errorf("aiclient: claude does not support embeddings")
}

func (c *ClaudeClient) Available(ctx context.Context) bool {
	// Claude is cloud-based, consider available if API key is set
	return c.apiKey != ""
}
