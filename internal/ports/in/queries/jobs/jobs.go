// Package jobs is the read use case "jobs": jobs, newest first, with live progress.
package jobs

import (
	"context"

	"github.com/brushknight/mergefs/internal/domain"
)

// Query is the request as data.
type Query struct {
	States []domain.JobState `json:"states,omitempty"`
	Limit  int               `json:"limit,omitempty"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, q Query) ([]domain.Job, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, q Query) ([]domain.Job, error)

func (f HandlerFunc) Handle(ctx context.Context, q Query) ([]domain.Job, error) { return f(ctx, q) }
