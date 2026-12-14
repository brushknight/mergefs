// Package scan is the write use case "scan": scan both storages now, in the background.
package scan

import (
	"context"
)

// Command is the request as data.
type Command struct {
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) error
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) error

func (f HandlerFunc) Handle(ctx context.Context, c Command) error { return f(ctx, c) }
