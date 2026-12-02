package aikey

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSetGetClear(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "llm.key")
	s := New(path, "")

	if s.Get() != "" {
		t.Fatalf("chiave inattesa all'avvio: %q", s.Get())
	}
	if err := s.Set("  sk-or-v1-abcdefghijklmnop  "); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := s.Get(); got != "sk-or-v1-abcdefghijklmnop" {
		t.Fatalf("Get: %q", got)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file chiave mancante: %v", err)
	}
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permessi %o, attesi 600", perm)
	}

	// Un'altra istanza vede la chiave dal file.
	s2 := New(path, "")
	if got := s2.Get(); got != "sk-or-v1-abcdefghijklmnop" {
		t.Fatalf("seconda istanza: %q", got)
	}

	if err := s.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if s.Get() != "" {
		t.Fatalf("chiave ancora presente dopo Clear")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file ancora presente: %v", err)
	}
}

func TestEnvPrecedence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "llm.key")
	if err := os.WriteFile(path, []byte("file-key-123456"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(path, "env-key-123456")
	if got := s.Get(); got != "env-key-123456" {
		t.Fatalf("Get: %q", got)
	}
	if err := s.Set("nuova-chiave-123"); !errors.Is(err, ErrManagedByEnv) {
		t.Fatalf("Set: atteso ErrManagedByEnv, ottenuto %v", err)
	}
	if err := s.Clear(); !errors.Is(err, ErrManagedByEnv) {
		t.Fatalf("Clear: atteso ErrManagedByEnv, ottenuto %v", err)
	}
	if st := s.Status(); st.Source != "env" || !st.Configured || st.Editable {
		t.Fatalf("stato inatteso: %+v", st)
	}
}

func TestMissingFileIsEmpty(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "assente.key"), "")
	if s.Get() != "" {
		t.Fatalf("chiave inattesa")
	}
	if st := s.Status(); st.Source != "none" || st.Configured {
		t.Fatalf("stato inatteso: %+v", st)
	}
}

func TestValidateAndMask(t *testing.T) {
	if err := Validate(""); !errors.Is(err, ErrEmptyKey) {
		t.Fatalf("vuota: %v", err)
	}
	if err := Validate("corta"); err == nil {
		t.Fatal("chiave corta accettata")
	}
	if err := Validate("chiave con spazio"); err == nil {
		t.Fatal("chiave con spazio accettata")
	}
	if err := Validate("sk-or-v1-1234567890"); err != nil {
		t.Fatalf("chiave valida rifiutata: %v", err)
	}
	if got := Mask("sk-or-v1-1234567890"); got != "sk-or-v1…7890" {
		t.Fatalf("Mask: %q", got)
	}
	if got := Mask(""); got != "" {
		t.Fatalf("Mask vuota: %q", got)
	}
}
