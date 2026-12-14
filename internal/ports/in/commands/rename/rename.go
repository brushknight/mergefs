// Package rename is the write use case "rename": rename a file or folder on both storages, never over anything.
package rename

import (
	"context"
)

// Command is the request as data.
type Command struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) error
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) error

func (f HandlerFunc) Handle(ctx context.Context, c Command) error { return f(ctx, c) }
