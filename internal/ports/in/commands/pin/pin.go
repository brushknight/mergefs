// Package pin is the write use case "pin": keep a file (or every file in a folder) on fast; pinning a stored file also brings it back.
package pin

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Command is the request as data.
type Command struct {
	Path   string `json:"path"`
	Pinned bool   `json:"pinned"`
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) (in.MoveResult, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) (in.MoveResult, error)

func (f HandlerFunc) Handle(ctx context.Context, c Command) (in.MoveResult, error) { return f(ctx, c) }
