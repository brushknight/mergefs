package domain

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrBadSetting is a setting the rules refuse.
var ErrBadSetting = errors.New("bad setting")

// Settings are what the owner saves: the addresses clients use to reach the merged folder. The service cannot
// work them out: it does not know the share's name or how clients reach the server.
type Settings struct {
	SMBAddress     string // smb://host/share[/folder]
	WindowsAddress string // \\host\share[\folder]; empty: worked out from the SMB address
}

// Check refuses an address of the wrong shape. Empty is fine (not set).
func (s Settings) Check() error {
	if a := s.SMBAddress; a != "" {
		u, err := url.Parse(a)
		if err != nil || !strings.EqualFold(u.Scheme, "smb") || u.Host == "" || strings.Trim(u.Path, "/") == "" || hasControl(a) {
			return fmt.Errorf("%w: the SMB address looks like smb://server/share", ErrBadSetting)
		}
	}
	if a := s.WindowsAddress; a != "" {
		parts := strings.Split(strings.TrimPrefix(a, `\\`), `\`)
		if !strings.HasPrefix(a, `\\`) || len(parts) < 2 || parts[0] == "" || parts[1] == "" || strings.Contains(a, "/") || hasControl(a) {
			return fmt.Errorf(`%w: the Windows address looks like \\server\share`, ErrBadSetting)
		}
	}
	return nil
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// WindowsAddress works out \\host\share\folder from smb://host/share/folder; "" when it is not an SMB address.
func WindowsAddress(smb string) string {
	u, err := url.Parse(smb)
	if err != nil || !strings.EqualFold(u.Scheme, "smb") || u.Hostname() == "" {
		return ""
	}
	p := strings.Trim(u.Path, "/") // decoded
	if p == "" {
		return ""
	}
	return `\\` + u.Hostname() + `\` + strings.ReplaceAll(p, "/", `\`)
}
