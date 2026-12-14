package domain

import "strings"

// SearchText is a search as the user typed it, ready to match: trimmed, case folded. ok is false for an empty one.
func SearchText(q string) (text string, byPath bool, ok bool) {
	q = strings.ToLower(strings.TrimSpace(q))
	return q, strings.Contains(q, "/"), q != ""
}

// MatchName: the name holds the text, case blind (text from SearchText).
func MatchName(text, name string) bool { return strings.Contains(strings.ToLower(name), text) }
