// Package tree is the read use case "tree": one folder's children, from both storages, joined with the index.
package tree

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct {
	Path   string `json:"path"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"` // 0: the default page
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.Tree, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.Tree, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.Tree, error) { return f(ctx, q) }
