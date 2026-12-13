//go:build linux

package fs

import (
	"bufio"
	"os"
	"strings"
)

// Mount checks that a folder is a mount point, from /proc/self/mountinfo. The service binds the folder that holds
// the merged folder read-only with rslave propagation, so it sees the mount mergefs-mount makes, and remakes.
type Mount struct {
	Path      string // "" = not checked
	MountInfo string // /proc/self/mountinfo
}

// Mounted reports whether Path is mounted.
func (m Mount) Mounted() (mounted, configured bool) {
	if m.Path == "" {
		return false, false
	}
	info := m.MountInfo
	if info == "" {
		info = "/proc/self/mountinfo"
	}
	f, err := os.Open(info)
	if err != nil {
		return false, true
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) > 4 && unescape(fields[4]) == m.Path {
			// answers: a dead FUSE mount is listed but cannot be read
			_, err := os.ReadDir(m.Path)
			return err == nil, true
		}
	}
	return false, true
}

func unescape(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}
