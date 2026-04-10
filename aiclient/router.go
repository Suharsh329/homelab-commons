package aiclient

import (
	"context"
	"fmt"
)

// Router selects the best available AI provider from a list.
type Router struct {
	providers []Client
	mode      RoutingMode
}

// NewRouter creates a router with the given providers tried in order.
func NewRouter(mode RoutingMode, providers ...Client) *Router {
	return &Router{providers: providers, mode: mode}
}

func (r *Router) Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error) {
	for _, p := range r.providers {
		if p.Available(ctx) {
			return p.Complete(ctx, req)
		}
	}
	return nil, fmt.Errorf("aiclient: no available provider")
}

func (r *Router) Embed(ctx context.Context, text string) ([]float32, error) {
	for _, p := range r.providers {
		if p.Available(ctx) {
			return p.Embed(ctx, text)
		}
	}
	return nil, fmt.Errorf("aiclient: no available provider for embedding")
}

func (r *Router) Available(ctx context.Context) bool {
	for _, p := range r.providers {
		if p.Available(ctx) {
			return true
		}
	}
	return false
}
