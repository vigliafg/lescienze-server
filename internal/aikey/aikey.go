// Package aikey stores the provider API key used by the optional AI features.
//
// The key can come from the environment (managed by the administrator) or from
// a small file owned by the service user, written by the onboarding page. The
// file is re-read when its modification time changes, so both servers that
// share it pick up a new key without a restart.
package aikey

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ErrManagedByEnv is returned when someone tries to change a key that comes
// from the environment: in that case the administrator owns the file.
var ErrManagedByEnv = errors.New("la chiave è gestita dall'amministratore tramite variabile d'ambiente")

// ErrEmptyKey is returned for an empty or whitespace-only key.
var ErrEmptyKey = errors.New("chiave vuota")

const statEvery = 2 * time.Second

// Store resolves and updates the key file.
type Store struct {
	path string
	env  string

	mu      sync.Mutex
	loaded  bool
	value   string
	modTime time.Time
	statAt  time.Time
}

// New builds a store. path may be empty: then only the environment key works.
func New(path, envKey string) *Store {
	return &Store{path: strings.TrimSpace(path), env: strings.TrimSpace(envKey)}
}

// Path returns the key file path (empty when not configured).
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Get returns the active key, or "" when none is configured. The environment
// has precedence; the file is re-read when it changes, at most every 2s.
func (s *Store) Get() string {
	if s == nil {
		return ""
	}
	if s.env != "" {
		return s.env
	}
	return s.fileKey()
}

func (s *Store) fileKey() string {
	if s.path == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	e := time.Now()
	if s.loaded && e.Sub(s.statAt) < statEvery {
		return s.value
	}
	s.statAt = e
	st, err := os.Stat(s.path)
	if err != nil {
		s.loaded, s.value = true, ""
		return ""
	}
	if s.loaded && st.ModTime().Equal(s.modTime) && s.value != "" {
		return s.value
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return s.value
	}
	s.loaded = true
	s.modTime = st.ModTime()
	s.value = strings.TrimSpace(string(raw))
	return s.value
}

// Set validates and writes the key atomically with 0600 permissions.
func (s *Store) Set(key string) error {
	if s == nil {
		return errors.New("archivio chiave non configurato")
	}
	if s.env != "" {
		return ErrManagedByEnv
	}
	if s.path == "" {
		return errors.New("nessun file di chiave configurato (--llm-key-file)")
	}
	key = Normalize(key)
	if err := Validate(key); err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cartella della chiave non creabile: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(key), 0o600); err != nil {
		return fmt.Errorf("scrittura chiave non riuscita: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("salvataggio chiave non riuscito: %w", err)
	}
	s.mu.Lock()
	s.loaded, s.value, s.modTime, s.statAt = true, key, time.Now(), time.Now()
	s.mu.Unlock()
	return nil
}

// Clear removes the stored key file.
func (s *Store) Clear() error {
	if s == nil {
		return nil
	}
	if s.env != "" {
		return ErrManagedByEnv
	}
	if s.path == "" {
		return nil
	}
	err := os.Remove(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("rimozione chiave non riuscita: %w", err)
	}
	s.mu.Lock()
	s.loaded, s.value, s.modTime, s.statAt = true, "", time.Time{}, time.Now()
	s.mu.Unlock()
	return nil
}

// Status is the JSON-friendly state shown by the onboarding page.
type Status struct {
	Configured bool   `json:"configured"`
	Source     string `json:"source"` // env | file | none
	Masked     string `json:"masked,omitempty"`
	Path       string `json:"path,omitempty"`
	Editable   bool   `json:"editable"`
}

// Status reports whether a key is available and where it comes from.
func (s *Store) Status() Status {
	st := Status{Source: "none", Path: s.Path(), Editable: s.env == ""}
	key := s.Get()
	if key != "" {
		st.Configured = true
		st.Masked = Mask(key)
		if s.env != "" {
			st.Source = "env"
		} else {
			st.Source = "file"
		}
	} else if s.env != "" {
		// Difensivo: env non vuoto implica una chiave; non dovrebbe accadere.
		st.Source = "env"
	}
	return st
}

// Normalize trims spaces and an optional "Bearer " prefix.
func Normalize(key string) string {
	key = strings.TrimSpace(key)
	key = strings.TrimPrefix(key, "Bearer ")
	return strings.TrimSpace(key)
}

// Validate rejects obviously malformed keys without assuming a provider
// prefix: local OpenAI-compatible endpoints may accept any token.
func Validate(key string) error {
	if key == "" {
		return ErrEmptyKey
	}
	if len(key) < 8 {
		return errors.New("chiave troppo corta")
	}
	if len(key) > 512 {
		return errors.New("chiave troppo lunga")
	}
	for _, r := range key {
		if r <= ' ' || r == 0x7f {
			return errors.New("la chiave contiene spazi o caratteri non validi")
		}
	}
	return nil
}

// Mask keeps a short recognisable prefix and the last four characters.
func Mask(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	if len(key) <= 12 {
		return "••••"
	}
	head := key
	if len(head) > 8 {
		head = head[:8]
	}
	return head + "…" + key[len(key)-4:]
}
