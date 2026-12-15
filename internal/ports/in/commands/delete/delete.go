// Package remove is the write use case "delete": remove a file or a folder from both storages: the only use case that removes a safe copy.
package remove

import (
	"context"

	"github.com/brushknight/mergefs/internal/ports/in"
)

// Command is the request as data.
type Command struct {
	Path    string `json:"path"`
	Confirm string `json:"confirm"` // must repeat the path
	// Files is how many files the person was shown for a folder: the delete is refused when the folder holds a
	// different number. Optional.
	Files *int `json:"files,omitempty"`
}

// Validate checks the request's shape.
func (c Command) Validate() error {
	if c.Confirm == "" {
		return in.ErrConfirm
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
