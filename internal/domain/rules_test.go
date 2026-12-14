package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCleanPath(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "a/b": "a/b", "/a//b/": "a/b", "./a/./b": "a/b"} {
		if got, ok := CleanPath(in); !ok || got != want {
			t.Errorf("CleanPath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"..", "a/../..", "../x", "a/..", "a\x00b", `a\b`} {
		if _, ok := CleanPath(bad); ok {
			t.Errorf("CleanPath(%q) accepted", bad)
		}
	}
}

func TestUnder(t *testing.T) {
	cases := []struct {
		p, dir string
		want   bool
	}{{"a/b", "a", true}, {"a", "a", true}, {"ab", "a", false}, {"a/b", "", true}, {"a0", "a", false}}
	for _, c := range cases {
		if Under(c.p, c.dir) != c.want {
			t.Errorf("Under(%q, %q) != %v", c.p, c.dir, c.want)
		}
	}
}

func TestState(t *testing.T) {
	h := []byte{1}
	cases := []struct {
		f    File
		want State
	}{
		{File{OnFast: true}, StateNew},
		{File{OnFast: true, OnSlow: true, Blake3: h}, StateReady},
		{File{OnFast: true, OnSlow: true, Blake3: h, SlowStale: true}, StateChanged},
		{File{OnSlow: true, Blake3: h}, StateStored},
		{File{OnSlow: true}, StateUnverified},
	}
	for _, c := range cases {
		if got := c.f.State(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.f, got, c.want)
		}
	}
}

func TestCheckToSlow(t *testing.T) {
	now := time.Unix(10000, 0)
	old := now.Add(-time.Hour).UnixNano()
	fresh := now.Add(-time.Minute).UnixNano()
	f := File{OnFast: true, MtimeNs: old}
	if err := CheckToSlow(f, false, now, 10*time.Minute, false); err != nil {
		t.Fatal(err)
	}
	pinned := f
	pinned.Pinned = true
	if err := CheckToSlow(pinned, false, now, 10*time.Minute, true); !errors.Is(err, ErrPinned) {
		t.Errorf("pinned: %v", err)
	}
	if err := CheckToSlow(f, true, now, 10*time.Minute, true); !errors.Is(err, ErrFastOnly) {
		t.Errorf("fast only: %v", err)
	}
	f.MtimeNs = fresh
	if err := CheckToSlow(f, false, now, 10*time.Minute, false); !errors.Is(err, ErrChangedRecently) {
		t.Errorf("recent: %v", err)
	}
	if err := CheckToSlow(f, false, now, 10*time.Minute, true); err != nil {
		t.Errorf("recent, forced: %v", err)
	}
	if err := CheckToSlow(File{OnSlow: true}, false, now, 0, true); !errors.Is(err, ErrNotOnFast) {
		t.Errorf("not on fast: %v", err)
	}
}

func TestCanDropFast(t *testing.T) {
	h := []byte{1, 2}
	other := []byte{9}
	f := File{OnFast: true, OnSlow: true, Blake3: h, Size: 5, MtimeNs: 7}
	st := Stat{Size: 5, MtimeNs: 7}
	if err := CanDropFast(f, st, h, h); err != nil {
		t.Fatal(err)
	}
	if err := CanDropFast(f, Stat{Size: 5, MtimeNs: 8}, h, h); !errors.Is(err, ErrFastChanged) {
		t.Errorf("changed: %v", err)
	}
	if err := CanDropFast(f, st, h, other); !errors.Is(err, ErrHashMismatch) {
		t.Errorf("slow differs: %v", err)
	}
	if err := CanDropFast(f, st, other, h); !errors.Is(err, ErrHashMismatch) {
		t.Errorf("fast differs: %v", err)
	}
	stale := f
	stale.SlowStale = true
	if err := CanDropFast(stale, st, h, h); !errors.Is(err, ErrNoSafeCopy) {
		t.Errorf("stale: %v", err)
	}
	nohash := f
	nohash.Blake3 = nil
	if err := CanDropFast(nohash, st, nil, nil); !errors.Is(err, ErrNoSafeCopy) {
		t.Errorf("no hash: %v", err)
	}
}

func TestCanReplaceSlow(t *testing.T) {
	if !CanReplaceSlow(File{}, false) {
		t.Error("nothing there")
	}
	if CanReplaceSlow(File{OnFast: true}, true) {
		t.Error("an unknown slow file must never be replaced")
	}
	if CanReplaceSlow(File{OnSlow: true}, true) {
		t.Error("a current slow copy must never be replaced")
	}
	if !CanReplaceSlow(File{OnSlow: true, SlowStale: true}, true) {
		t.Error("a stale slow copy is replaced")
	}
}

func TestMargin(t *testing.T) {
	m := Margin{Percent: 5, Bytes: 50 << 30}
	if got := m.For(500 << 30); got != 25<<30 {
		t.Errorf("small drive: %d", got)
	}
	if got := m.For(4 << 40); got != 50<<30 {
		t.Errorf("big drive: %d", got)
	}
	if err := CheckRoom(100, 200, 1000, Margin{Percent: 10}); err != nil {
		t.Error(err)
	}
	if err := CheckRoom(101, 200, 1000, Margin{Percent: 10}); !errors.Is(err, ErrNoRoom) {
		t.Errorf("no room: %v", err)
	}
}

func TestNeedsProtect(t *testing.T) {
	now := time.Unix(10000, 0)
	settled := now.Add(-2 * time.Minute).UnixNano()
	f := File{OnFast: true, MtimeNs: settled}
	if !NeedsProtect(f, false, now, time.Minute) {
		t.Error("new and settled")
	}
	if NeedsProtect(f, true, now, time.Minute) {
		t.Error("fast only")
	}
	f.MtimeNs = now.UnixNano()
	if NeedsProtect(f, false, now, time.Minute) {
		t.Error("still changing")
	}
	r := File{OnFast: true, OnSlow: true, Blake3: []byte{1}, MtimeNs: settled}
	if NeedsProtect(r, false, now, time.Minute) {
		t.Error("ready")
	}
	r.SlowStale = true
	if !NeedsProtect(r, false, now, time.Minute) {
		t.Error("changed after protect")
	}
}

func TestSearchText(t *testing.T) {
	if _, _, ok := SearchText("  "); ok {
		t.Fatal("blank is no search")
	}
	q, byPath, _ := SearchText(" Shoot/A ")
	if q != "shoot/a" || !byPath {
		t.Fatalf("%q %v", q, byPath)
	}
	if !MatchName("c000", "C0001.MP4") || MatchName("c000", "B0001.MP4") {
		t.Fatal("match")
	}
}

func TestSettingsCheck(t *testing.T) {
	good := []Settings{
		{},
		{SMBAddress: "smb://nas.example/media"},
		{SMBAddress: "smb://nas.example/media/shoots", WindowsAddress: `\\nas.example\media`},
		{SMBAddress: "SMB://Nas/Media%20Share"},
	}
	for _, s := range good {
		if err := s.Check(); err != nil {
			t.Errorf("%+v: %v", s, err)
		}
	}
	bad := []Settings{
		{SMBAddress: "nas.example/media"},
		{SMBAddress: "smb://nas.example"},
		{SMBAddress: "smb:///media"},
		{SMBAddress: "smb://nas/media\n"},
		{WindowsAddress: `\\nas`},
		{WindowsAddress: `//nas/media`},
		{WindowsAddress: `\\nas\media/x`},
	}
	for _, s := range bad {
		if err := s.Check(); !errors.Is(err, ErrBadSetting) {
			t.Errorf("%+v: %v", s, err)
		}
	}
}

func TestWindowsAddress(t *testing.T) {
	for smb, want := range map[string]string{
		"smb://nas.example/media":       `\\nas.example\media`,
		"smb://nas/media/2026/shoots/":  `\\nas\media\2026\shoots`,
		"smb://nas/Media%20Share/a%2Bb": `\\nas\Media Share\a+b`,
		"smb://user@nas/media":          `\\nas\media`,
		"not an address":                "",
		"":                              "",
	} {
		if got := WindowsAddress(smb); got != want {
			t.Errorf("%q: %q, want %q", smb, got, want)
		}
	}
}

func TestRate(t *testing.T) {
	var r Rate
	t0 := time.Unix(1000, 0)
	if _, ok := r.PerSecond(); ok {
		t.Fatal("no samples, no speed")
	}
	r.Add(t0, 0)
	r.Add(t0.Add(500*time.Millisecond), 50)
	if _, ok := r.PerSecond(); ok {
		t.Fatal("under a second is too little to tell")
	}
	r.Add(t0.Add(2*time.Second), 200)
	if v, ok := r.PerSecond(); !ok || v != 100 {
		t.Fatalf("speed %v %v", v, ok)
	}
	// old samples fall out of the window
	r.Add(t0.Add(20*time.Second), 200)
	r.Add(t0.Add(22*time.Second), 600)
	if v, _ := r.PerSecond(); v != 200 {
		t.Fatalf("windowed %v", v)
	}
	if s, ok := SecondsLeft(1000, 200); !ok || s != 5 {
		t.Fatalf("left %v", s)
	}
	if _, ok := SecondsLeft(1000, 0); ok {
		t.Fatal("no speed, no time left")
	}
}

func TestGroupState(t *testing.T) {
	for want, g := range map[string]GroupStats{
		"queued":    {Queued: 3},
		"running":   {Queued: 2, Running: 1, Done: 1},
		"done":      {Done: 3},
		"failed":    {Failed: 2},
		"partial":   {Done: 1, Failed: 1},
		"cancelled": {Cancelled: 2},
	} {
		if got := g.State(); got != want {
			t.Errorf("%+v: %s, want %s", g, got, want)
		}
	}
}
