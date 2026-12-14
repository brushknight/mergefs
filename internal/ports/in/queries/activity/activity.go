// Package activity is the read use case "activity": each move people asked for as one line, with progress, speed
// and time left, newest first; and how much background work is open.
package activity

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct {
	Limit int `json:"limit,omitempty"` // moves; 0: the default
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.Activity, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.Activity, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.Activity, error) { return f(ctx, q) }
