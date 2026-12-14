// Package canceljob is the write use case "cancel job": cancel a queued or running job, or every open job of a move. The source copy is never touched.
package canceljob

import (
	"context"
	"fmt"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Command is the request as data.
type Command struct {
	ID    int64 `json:"id,omitempty"`    // one job
	Group int64 `json:"group,omitempty"` // or every open job of a move
}

// Validate wants one of the two.
func (c Command) Validate() error {
	if (c.ID > 0) == (c.Group > 0) {
		return fmt.Errorf("%w: a job id or a move's group", in.ErrBadQuery)
	}
	return nil
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) error
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) error

func (f HandlerFunc) Handle(ctx context.Context, c Command) error { return f(ctx, c) }
