// Package totals is the read use case "totals": how many files and folders the merged folder holds, and where.
package totals

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct{}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.Totals, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.Totals, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.Totals, error) { return f(ctx, q) }
