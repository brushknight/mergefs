// Package fileinfo is the read use case "file info": one file in detail.
package fileinfo

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Query is the request as data.
type Query struct {
	Path string `json:"path"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (in.FileInfo, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (in.FileInfo, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (in.FileInfo, error) { return f(ctx, q) }
