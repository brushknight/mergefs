// Package job is the read use case "job": one job, with live progress.
package job

import (
	"context"

	"github.com/brushknight/mergefs/internal/domain"
)

// Query is the request as data.
type Query struct {
	ID int64 `json:"id"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) (domain.Job, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) (domain.Job, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) (domain.Job, error) { return f(ctx, q) }
