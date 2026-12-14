package app_test

import (
	"errors"
	"testing"

	"github.com/brushknight/mergefs/internal/domain"
	"github.com/brushknight/mergefs/internal/ports/in"
)

func str(s string) *string { return &s }

func TestSettings(t *testing.T) {
	e := newEnv(t)
	st, err := e.svc.Settings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.MergedFolder.ServerPath != "/srv/media" || st.MergedFolder.Mounted != "not checked" || st.MergedFolder.SMBAddress != "" {
		t.Fatalf("defaults %+v", st.MergedFolder)
	}
	if len(st.Storages) != 2 || st.Storages[0].Name != "fast" || st.Storages[1].Path != e.slowShown || st.TokenSource != "file" || st.ScanEverySeconds != 600 {
		t.Fatalf("defaults %+v", st)
	}

	// an SMB address; the Windows one follows it until one is saved
	res, err := e.svc.UpdateSettings(e.ctx, str("smb://nas.example/media"), nil, false)
	if err != nil || res.Token != "" {
		t.Fatalf("update: %v %+v", err, res)
	}
	if mf := res.Settings.MergedFolder; mf.SMBAddress != "smb://nas.example/media" || mf.WindowsAddress != `\\nas.example\media` || !mf.WindowsFromSMB {
		t.Fatalf("after smb %+v", mf)
	}
	res, _ = e.svc.UpdateSettings(e.ctx, nil, str(`\\files\media`), false)
	if mf := res.Settings.MergedFolder; mf.SMBAddress != "smb://nas.example/media" || mf.WindowsAddress != `\\files\media` || mf.WindowsFromSMB {
		t.Fatalf("after windows %+v", mf)
	}
	// kept: read back from the index
	st, _ = e.svc.Settings(e.ctx)
	if st.MergedFolder.WindowsAddress != `\\files\media` {
		t.Fatalf("kept %+v", st.MergedFolder)
	}
	// a bad address changes nothing
	if _, err := e.svc.UpdateSettings(e.ctx, str("nas/media"), nil, false); !errors.Is(err, domain.ErrBadSetting) {
		t.Fatalf("bad smb: %v", err)
	}
	if st, _ = e.svc.Settings(e.ctx); st.MergedFolder.SMBAddress != "smb://nas.example/media" {
		t.Fatal("a refused update changed the settings")
	}
	// clearing
	res, _ = e.svc.UpdateSettings(e.ctx, str(""), str(""), false)
	if mf := res.Settings.MergedFolder; mf.SMBAddress != "" || mf.WindowsAddress != "" {
		t.Fatalf("cleared %+v", mf)
	}
}

func TestRotateToken(t *testing.T) {
	e := newEnv(t)
	res, err := e.svc.UpdateSettings(e.ctx, nil, nil, true)
	if err != nil || res.Token != "new-token-1" {
		t.Fatalf("rotate: %v %+v", err, res)
	}
	e.tokens.source = "env"
	if _, err := e.svc.UpdateSettings(e.ctx, str("smb://nas/media"), nil, true); !errors.Is(err, in.ErrTokenFromEnv) {
		t.Fatalf("env token: %v", err)
	}
	if st, _ := e.svc.Settings(e.ctx); st.MergedFolder.SMBAddress != "" {
		t.Fatal("a refused rotation saved the rest")
	}
}
