// Package canceljob is the write use case "cancel job": cancel a queued or running job. The source copy is never touched.
package canceljob

import (
	"context"
)

// Command is the request as data.
type Command struct {
	ID int64 `json:"id"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) error
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) error

func (f HandlerFunc) Handle(ctx context.Context, c Command) error { return f(ctx, c) }
