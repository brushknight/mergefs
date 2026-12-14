// Package drives is the read use case "drives": both storages' capacity.
package drives

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct {
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) ([]in.Drive, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) ([]in.Drive, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) ([]in.Drive, error) { return f(ctx, q) }
