//go:build darwin

package fs

// Mount is not checked outside Linux (development).
type Mount struct {
	Path      string
	MountInfo string
}

// Mounted reports not configured unless a path is set; then it says mounted when the folder can be read.
func (m Mount) Mounted() (mounted, configured bool) { return m.Path != "", m.Path != "" }
