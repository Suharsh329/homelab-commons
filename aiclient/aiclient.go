// Package aiclient provides HTTP clients for AI providers (Ollama, OpenAI-compatible, Claude)
// and a router that selects the best available provider.
package aiclient

import "context"

// Client is the common interface for all AI providers.
type Client interface {
	Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
	Embed(ctx context.Context, text string) ([]float32, error)
	Available(ctx context.Context) bool
}

// CompletionRequest is the input for a completion call.
type CompletionRequest struct {
	SystemPrompt string
	UserMessage  string
	Model        string
	Temperature  float64
	MaxTokens    int
}

// CompletionResponse is the output of a completion call.
type CompletionResponse struct {
	Content string
	Model   string
	Usage   TokenUsage
}

// TokenUsage reports token consumption.
type TokenUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// RoutingMode controls how the router selects a provider.
type RoutingMode int

const (
	ModeAuto  RoutingMode = iota // try each provider in order
	ModeLocal                    // only use local providers (e.g. Ollama)
	ModeCloud                    // only use cloud providers
)
