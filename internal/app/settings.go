package app

import (
	"context"
	"fmt"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
	settingsupdate "github.com/brushknight/mergefs/internal/ports/in/commands/settings_update"
)

// settings is what the settings screen shows. The paths are the server's (what compose was given), never the
// container's own.
func (s *Service) settings(ctx context.Context) (in.Settings, error) {
	saved, err := s.saved.Settings(ctx)
	if err != nil {
		return in.Settings{}, err
	}
	mf := in.MergedFolder{ServerPath: s.cfg.MediaPath, Mounted: s.health(ctx).Media,
		SMBAddress: saved.SMBAddress, WindowsAddress: saved.WindowsAddress}
	if mf.WindowsAddress == "" {
		mf.WindowsAddress = domain.WindowsAddress(saved.SMBAddress)
		mf.WindowsFromSMB = mf.WindowsAddress != ""
	}
	return in.Settings{
		MergedFolder: mf,
		Storages: []in.StoragePath{
			{Name: string(domain.Fast), Path: s.cfg.FastPath},
			{Name: string(domain.Slow), Path: s.cfg.SlowPath},
		},
		TokenSource:      s.tokens.Source(),
		ScanEverySeconds: int64(s.cfg.ScanEvery.Seconds()),
	}, nil
}

// updateSettings checks the whole change before saving any of it. A rotation is refused up front when the token
// comes from MERGEFS_TOKEN (it would come back on the next start); it runs last, after the save.
func (s *Service) updateSettings(ctx context.Context, c settingsupdate.Command) (in.SettingsUpdated, error) {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	if c.RotateToken && s.tokens.Source() == "env" {
		return in.SettingsUpdated{}, in.ErrTokenFromEnv
	}
	cur, err := s.saved.Settings(ctx)
	if err != nil {
		return in.SettingsUpdated{}, err
	}
	next := c.ToDomain(cur)
	if err := next.Check(); err != nil {
		return in.SettingsUpdated{}, err
	}
	if next != cur {
		if err := s.saved.SaveSettings(ctx, next); err != nil {
			return in.SettingsUpdated{}, err
		}
	}
	var res in.SettingsUpdated
	if c.RotateToken {
		if res.Token, err = s.tokens.Rotate(); err != nil {
			return in.SettingsUpdated{}, fmt.Errorf("rotate the token: %w", err)
		}
		s.log.Info("token rotated: the old one no longer works")
	}
	if res.Settings, err = s.settings(ctx); err != nil {
		return in.SettingsUpdated{}, err
	}
	s.ev.Publish(domain.Event{Type: "settings"})
	return res, nil
}
