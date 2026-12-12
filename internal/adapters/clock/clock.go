// Package clock is the wall clock adapter.
package clock

import (
	"time"

	"github.com/brushknight/mergefs/internal/ports/out"
)

// System implements out.Clock with time.Now.
type System struct{}

var _ out.Clock = System{}

// Now is the current time.
func (System) Now() time.Time { return time.Now() }
