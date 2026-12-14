// Package search is the read use case "search": files and folders across the whole merged folder, by name, or by
// path when the text has a slash in it. Paged.
package search

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct {
	Text   string `json:"q"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"` // 0: the default page
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.Search, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.Search, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.Search, error) { return f(ctx, q) }
