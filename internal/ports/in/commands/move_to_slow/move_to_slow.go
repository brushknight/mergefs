// Package movetoslow is the write use case "move to slow": release the fast copies of files (or of every file in folders); each gets a checked safe copy first.
package movetoslow

import (
	"context"
	"fmt"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Command is the request as data.
type Command struct {
	Paths []string `json:"paths,omitempty"`
	// Query moves the files a search for it matches, instead of Paths ("All to fast" on search results).
	Query string `json:"query,omitempty"`
	Force bool   `json:"force,omitempty"` // also files changed recently
}

// Validate checks the request's shape; the rules on the files are the handler's.
func (c Command) Validate() error {
	if (len(c.Paths) == 0) == (c.Query == "") {
		return fmt.Errorf("%w: give paths or a query", in.ErrBadPath)
	}
	return nil
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) (in.MoveResult, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) (in.MoveResult, error)

func (f HandlerFunc) Handle(ctx context.Context, c Command) (in.MoveResult, error) { return f(ctx, c) }
