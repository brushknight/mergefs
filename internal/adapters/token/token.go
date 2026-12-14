// Package token keeps the one access token: MERGEFS_TOKEN when set, else a file in the data folder, made on the
// first start. Rotating writes a new token to the file; the old one stops working at once.
package token

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrFromEnv: the token is MERGEFS_TOKEN's, so only a change there changes it.
var ErrFromEnv = errors.New("the token is set by MERGEFS_TOKEN")

// Store is the token.
type Store struct {
	mu   sync.RWMutex
	cur  string
	path string
	env  bool
}

// Open uses envToken when set, else the token file in dir, else makes one there (made reports that: print it).
func Open(dir, envToken string) (s *Store, made bool, err error) {
	s = &Store{path: filepath.Join(dir, "token")}
	if t := strings.TrimSpace(envToken); t != "" {
		s.cur, s.env = t, true
		return s, false, nil
	}
	if b, err := os.ReadFile(s.path); err == nil && strings.TrimSpace(string(b)) != "" {
		s.cur = strings.TrimSpace(string(b))
		return s, false, nil
	}
	t, err := newToken()
	if err != nil {
		return nil, false, err
	}
	if err := s.write(t); err != nil {
		return nil, false, err
	}
	s.cur = t
	return s, true, nil
}

// Current is the token, to show once after it was made.
func (s *Store) Current() string { return s.current() }

func (s *Store) current() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

// Valid compares in constant time.
func (s *Store) Valid(t string) bool {
	cur := s.current()
	return cur != "" && subtle.ConstantTimeCompare([]byte(t), []byte(cur)) == 1
}

// Source is env or file.
func (s *Store) Source() string {
	if s.env {
		return "env"
	}
	return "file"
}

// Rotate makes, keeps and returns a new token.
func (s *Store) Rotate() (string, error) {
	if s.env {
		return "", ErrFromEnv
	}
	t, err := newToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(t); err != nil {
		return "", err
	}
	s.cur = t
	return t, nil
}

// write replaces the file whole: a crash leaves the old token or the new one, never half of one.
func (s *Store) write(t string) error {
	tmp := s.path + ".new"
	if err := os.WriteFile(tmp, []byte(t+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
