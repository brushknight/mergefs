// Package settingsupdate is the write use case "settings update": save the merged folder's SMB and Windows
// addresses, and rotate the access token.
package settingsupdate

import (
	"context"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

// Command is the request as data. A nil address is left as it is; "" clears it.
type Command struct {
	SMBAddress     *string `json:"smb_address,omitempty"`
	WindowsAddress *string `json:"windows_address,omitempty"`
	RotateToken    bool    `json:"rotate_token,omitempty"`
}

// ToDomain applies the command to the saved settings.
func (c Command) ToDomain(cur domain.Settings) domain.Settings {
	if c.SMBAddress != nil {
		cur.SMBAddress = *c.SMBAddress
	}
	if c.WindowsAddress != nil {
		cur.WindowsAddress = *c.WindowsAddress
	}
	return cur
}

// Handler runs the use case. The REST and MCP adapters depend on it; app implements it.
type Handler interface {
	Handle(ctx context.Context, c Command) (in.SettingsUpdated, error)
}

// HandlerFunc lets a function be a Handler (tests).
type HandlerFunc func(ctx context.Context, c Command) (in.SettingsUpdated, error)

func (f HandlerFunc) Handle(ctx context.Context, c Command) (in.SettingsUpdated, error) {
	return f(ctx, c)
}
