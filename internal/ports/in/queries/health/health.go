// Package health is the read use case "health": the index answers and the merged folder is mounted.
package health

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct {
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.Health, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.Health, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.Health, error) { return f(ctx, q) }
