package media

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Directory serves PDFs from an extracted directory. It accepts both a flat
// layout (all files in root) and the layout used by the ISO ("articoli/...").
type Directory struct {
	root string
}

// OpenDirectory validates root and returns a directory provider.
func OpenDirectory(root string) (*Directory, error) {
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s non è una cartella", root)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &Directory{root: filepath.Clean(abs)}, nil
}

// Kind implements Provider.
func (d *Directory) Kind() Kind { return KindDirectory }

// Close implements Provider.
func (d *Directory) Close() error { return nil }

// Root returns the directory served.
func (d *Directory) Root() string { return d.root }

// Open implements Provider. The name must stay inside the root directory.
func (d *Directory) Open(name string) (io.ReadSeekCloser, int64, error) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	if name == "" {
		return nil, 0, fmt.Errorf("%w: nome vuoto", ErrNotFound)
	}
	for _, part := range strings.Split(filepath.ToSlash(name), "/") {
		if part == ".." {
			return nil, 0, fmt.Errorf("%w: %s", ErrNotFound, name)
		}
	}
	candidates := []string{name}
	if !strings.HasPrefix(name, "articoli/") {
		candidates = append(candidates, filepath.Join("articoli", name))
	}
	for _, cand := range candidates {
		path, ok := safeJoin(d.root, cand)
		if !ok {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			f.Close()
			continue
		}
		return f, st.Size(), nil
	}
	return nil, 0, fmt.Errorf("%w: %s", ErrNotFound, name)
}

// safeJoin joins base and rel, rejecting paths that escape base.
func safeJoin(base, rel string) (string, bool) {
	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if cleaned == "." || cleaned == ".." ||
		strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) ||
		filepath.IsAbs(cleaned) {
		return "", false
	}
	full := filepath.Join(base, cleaned)
	relCheck, err := filepath.Rel(base, full)
	if err != nil || relCheck == ".." ||
		strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", false
	}
	return full, true
}

// New returns the best provider for the configured paths: the ISO image if
// present, otherwise the directory, otherwise None (text-only distribution).
func New(isoPath, dir string) (Provider, error) {
	if isoPath != "" {
		return OpenISO(isoPath)
	}
	if dir != "" {
		return OpenDirectory(dir)
	}
	return None{}, nil
}
