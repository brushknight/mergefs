// Package fastonly is the write use case "fast only": mark a folder fast only (never protected, never stored away), or clear the mark.
package fastonly

import (
	"context"
)

// Command is the request as data.
type Command struct {
	Path     string `json:"path"`
	FastOnly bool   `json:"fast_only"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) error
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) error

func (f HandlerFunc) Handle(ctx context.Context, c Command) error { return f(ctx, c) }
