package isobuild_test

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"lescienze/internal/isobuild"
	"lescienze/internal/media"
)

type memFile struct {
	r *bytes.Reader
}

func (m *memFile) Read(p []byte) (int, error) { return m.r.Read(p) }
func (m *memFile) Seek(off int64, whence int) (int64, error) {
	return m.r.Seek(off, whence)
}
func (m *memFile) Close() error { return nil }

func TestCreateAndRead(t *testing.T) {
	dir := t.TempDir()
	isoPath := filepath.Join(dir, "test.iso")

	files := make([]isobuild.File, 0, 400)
	for i := 0; i < 400; i++ {
		size := 100 + (i*37)%5000
		if i == 7 {
			size = 300000 // multiple sectors
		}
		data := make([]byte, size)
		if _, err := rand.Read(data); err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("2002_%03d_%d.pdf", i/10, i%10)
		files = append(files, isobuild.File{
			Name: name,
			Size: int64(len(data)),
			Open: func() (io.ReadSeekCloser, error) { return &memFile{r: bytes.NewReader(data)}, nil },
		})
	}

	if err := isobuild.Create(isoPath, files); err != nil {
		t.Fatal(err)
	}

	iso, err := media.OpenISO(isoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer iso.Close()

	if !iso.Joliet() {
		t.Fatal("immagine senza Joliet")
	}
	if iso.Count() != len(files) {
		t.Fatalf("file: attesi %d, trovati %d", len(files), iso.Count())
	}
	for _, f := range files {
		r, size, err := iso.Open("articoli/" + f.Name)
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		if size != f.Size {
			t.Errorf("%s: dimensione %d, attesa %d", f.Name, size, f.Size)
		}
		got, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(got)) != f.Size {
			t.Errorf("%s: letti %d byte, attesi %d", f.Name, len(got), f.Size)
		}
	}
}
