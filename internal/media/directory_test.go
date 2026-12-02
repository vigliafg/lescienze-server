package media

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryOpen(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "articoli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "flat.pdf"), []byte("%PDF-flat"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "articoli", "nested.pdf"), []byte("%PDF-nested"), 0o644); err != nil {
		t.Fatal(err)
	}

	d, err := OpenDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind() != KindDirectory {
		t.Errorf("kind = %q", d.Kind())
	}

	cases := map[string]string{
		"flat.pdf":            "%PDF-flat",
		"articoli/nested.pdf": "%PDF-nested",
		"nested.pdf":          "%PDF-nested",
	}
	for name, want := range cases {
		r, size, err := d.Open(name)
		if err != nil {
			t.Errorf("Open(%q): %v", name, err)
			continue
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil || string(data) != want {
			t.Errorf("Open(%q) = %q, %v", name, data, err)
		}
		if int64(len(data)) != size {
			t.Errorf("Open(%q): size %d, letti %d", name, size, len(data))
		}
	}

	for _, name := range []string{"", "manca.pdf", "../flat.pdf", "articoli/../../flat.pdf", "/etc/passwd"} {
		if _, _, err := d.Open(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("Open(%q): atteso ErrNotFound, ottenuto %v", name, err)
		}
	}
}

func TestDirectoryRejectsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.pdf")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDirectory(path); err == nil {
		t.Error("atteso errore su un file invece di una cartella")
	}
}

func TestNewProvider(t *testing.T) {
	if p, err := New("", ""); err != nil || p.Kind() != KindNone {
		t.Errorf("New vuoto = %v, %v", p, err)
	}
	root := t.TempDir()
	p, err := New("", root)
	if err != nil || p.Kind() != KindDirectory {
		t.Errorf("New directory = %v, %v", p, err)
	}
	if _, err := New(filepath.Join(root, "manca.iso"), ""); err == nil {
		t.Error("atteso errore per ISO inesistente")
	}
}
