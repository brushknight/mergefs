package domain

import (
	"path"
	"strings"
)

// Names the service writes into the branches itself. They are never listed, indexed, protected or moved.
const (
	PartSuffix     = ".mergefs-part"      // a copy being written: name.mergefs-part next to its final name
	FastOnlyMarker = ".mergefs-fast-only" // in a folder on fast: nothing under it is ever protected or stored away
	PinsFile       = ".mergefs-pinned"    // in a folder on fast: names of its files kept on fast, one per line
)

// Internal reports whether a file name is one the service never lists or moves: its own files, and macOS's
// .DS_Store (Finder writes one per folder; it is not the user's data).
func Internal(name string) bool {
	return strings.HasSuffix(name, PartSuffix) || name == FastOnlyMarker || name == PinsFile || name == ".DS_Store"
}

// CleanPath checks a path given by a client and returns it in the index's form: relative, slash separated, no
// "." or ".." parts. "" (or "/") is the root folder. ok is false for anything that would leave the branch.
func CleanPath(p string) (string, bool) {
	if strings.ContainsRune(p, 0) || strings.Contains(p, "\\") {
		return "", false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", false
		}
	}
	c := strings.Trim(path.Clean("/"+p), "/")
	return c, true
}

// Under reports whether p is dir itself or inside it. The root ("") holds everything.
func Under(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}

// Parent is the folder that holds p ("" for a top-level entry).
func Parent(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

// Base is p's last part.
func Base(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// Join joins a folder and a name in the index's form.
func Join(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}
