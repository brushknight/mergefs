package token

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMadeOnceThenKept(t *testing.T) {
	dir := t.TempDir()
	s, made, err := Open(dir, "")
	if err != nil || !made || s.Source() != "file" {
		t.Fatalf("first open: made %v source %s err %v", made, s.Source(), err)
	}
	first := s.current()
	if len(first) != 64 || !s.Valid(first) || s.Valid("") || s.Valid(first+"x") {
		t.Fatalf("token %q", first)
	}
	fi, _ := os.Stat(filepath.Join(dir, "token"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	again, made, _ := Open(dir, "")
	if made || again.current() != first {
		t.Fatal("a second start keeps the token")
	}
}

func TestRotate(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := Open(dir, "")
	old := s.current()
	nt, err := s.Rotate()
	if err != nil || nt == old || !s.Valid(nt) || s.Valid(old) {
		t.Fatalf("rotate: %v", err)
	}
	re, _, _ := Open(dir, "")
	if !re.Valid(nt) {
		t.Fatal("the new token is kept for the next start")
	}
}

func TestFromEnv(t *testing.T) {
	dir := t.TempDir()
	s, made, _ := Open(dir, "  set-by-env ")
	if made || s.Source() != "env" || !s.Valid("set-by-env") {
		t.Fatal("env token")
	}
	if _, err := s.Rotate(); err == nil {
		t.Fatal("an env token cannot be rotated here")
	}
	if _, err := os.Stat(filepath.Join(dir, "token")); err == nil {
		t.Fatal("nothing written")
	}
}
