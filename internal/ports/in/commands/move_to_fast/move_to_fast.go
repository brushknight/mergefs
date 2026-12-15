// Package movetofast is the write use case "move to fast": copy stored files (or every file in folders) back to fast. Refused whole when fast would be left with too little free space.
package movetofast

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
