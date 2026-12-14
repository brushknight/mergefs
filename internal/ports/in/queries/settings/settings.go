// Package settings is the read use case "settings": the merged folder's addresses and state, the storage folders,
// where the token comes from. Never the token itself.
package settings

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct{}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.Settings, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.Settings, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.Settings, error) { return f(ctx, q) }
