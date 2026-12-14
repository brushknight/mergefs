// Package usecases bundles every command and query handler. The REST and MCP adapters take this bundle, so they
// depend on the use cases' ports only, never on app.
package usecases

import (
	"github.com/brushknight/mergefs/internal/ports/in/commands/cancel_job"
	remove "github.com/brushknight/mergefs/internal/ports/in/commands/delete"
	"github.com/brushknight/mergefs/internal/ports/in/commands/fast_only"
	"github.com/brushknight/mergefs/internal/ports/in/commands/move_to_fast"
	"github.com/brushknight/mergefs/internal/ports/in/commands/move_to_slow"
	"github.com/brushknight/mergefs/internal/ports/in/commands/pin"
	"github.com/brushknight/mergefs/internal/ports/in/commands/rename"
	"github.com/brushknight/mergefs/internal/ports/in/commands/scan"
	settingsupdate "github.com/brushknight/mergefs/internal/ports/in/commands/settings_update"
	"github.com/brushknight/mergefs/internal/ports/in/queries/activity"
	"github.com/brushknight/mergefs/internal/ports/in/queries/drives"
	"github.com/brushknight/mergefs/internal/ports/in/queries/file_info"
	"github.com/brushknight/mergefs/internal/ports/in/queries/health"
	"github.com/brushknight/mergefs/internal/ports/in/queries/job"
	"github.com/brushknight/mergefs/internal/ports/in/queries/jobs"
	"github.com/brushknight/mergefs/internal/ports/in/queries/search"
	"github.com/brushknight/mergefs/internal/ports/in/queries/settings"
	"github.com/brushknight/mergefs/internal/ports/in/queries/totals"
	"github.com/brushknight/mergefs/internal/ports/in/queries/tree"
)

// Commands change something.
type Commands struct {
	MoveToFast     movetofast.Handler
	MoveToSlow     movetoslow.Handler
	Pin            pin.Handler
	FastOnly       fastonly.Handler
	Delete         remove.Handler
	Rename         rename.Handler
	CancelJob      canceljob.Handler
	Scan           scan.Handler
	SettingsUpdate settingsupdate.Handler
}

// Queries only read.
type Queries struct {
	Drives   drives.Handler
	Tree     tree.Handler
	FileInfo fileinfo.Handler
	Jobs     jobs.Handler
	Job      job.Handler
	Health   health.Handler
	Search   search.Handler
	Totals   totals.Handler
	Settings settings.Handler
	Activity activity.Handler
}

// UseCases is every handler.
type UseCases struct {
	Commands
	Queries
}
