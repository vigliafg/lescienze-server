package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf16"
)

// ErrNotFound is returned when a file is not present in the media pack.
var ErrNotFound = errors.New("file non trovato")

const sectorSize = 2048

// entry is a file or directory inside the ISO image.
type entry struct {
	extent uint32
	size   uint32
	isDir  bool
}

// ISO reads article PDFs directly from an ISO9660 image with Joliet names.
//
// The image is opened once and kept open; each PDF is served through a
// SectionReader, so HTTP Range requests read only the requested bytes and no
// extraction or cache directory is needed.
type ISO struct {
	f        *os.File
	size     int64
	block    uint32
	volumeID string
	joliet   bool
	root     entry
	files    map[string]entry  // lower-case path -> entry
	names    map[string]string // lower-case path -> original path
}

// OpenISO parses the volume descriptors and the directory tree of path.
func OpenISO(path string) (*ISO, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	iso := &ISO{
		f:     f,
		size:  st.Size(),
		block: sectorSize,
		files: make(map[string]entry),
		names: make(map[string]string),
	}
	if err := iso.readDescriptors(); err != nil {
		f.Close()
		return nil, err
	}
	if err := iso.walk(); err != nil {
		f.Close()
		return nil, err
	}
	return iso, nil
}

// Kind implements Provider.
func (i *ISO) Kind() Kind { return KindISO }

// Close releases the image file.
func (i *ISO) Close() error { return i.f.Close() }

// Joliet reports whether the image was read through its Joliet tree.
func (i *ISO) Joliet() bool { return i.joliet }

// VolumeID is the volume identifier stored in the descriptor.
func (i *ISO) VolumeID() string { return i.volumeID }

// Count returns the number of files found in the image.
func (i *ISO) Count() int { return len(i.files) }

// Paths returns the original file paths, sorted.
func (i *ISO) Paths() []string {
	out := make([]string, 0, len(i.names))
	for _, name := range i.names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Open implements Provider. The name may be an archive file name
// ("2002_411_7.pdf") or a full ISO path ("articoli/2002_411_7.pdf").
func (i *ISO) Open(name string) (io.ReadSeekCloser, int64, error) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	if name == "" {
		return nil, 0, fmt.Errorf("%w: nome vuoto", ErrNotFound)
	}
	candidates := []string{name, "articoli/" + name}
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		candidates = append(candidates, name[idx+1:])
	}
	for _, cand := range candidates {
		e, ok := i.files[strings.ToLower(cand)]
		if !ok {
			continue
		}
		sr := io.NewSectionReader(i.f, int64(e.extent)*int64(i.block), int64(e.size))
		return &sectionReader{sr}, int64(e.size), nil
	}
	return nil, 0, fmt.Errorf("%w: %s", ErrNotFound, name)
}

type sectionReader struct{ *io.SectionReader }

func (s *sectionReader) Close() error { return nil }

func (i *ISO) readDescriptors() error {
	buf := make([]byte, sectorSize)
	var primary, supplementary []byte
scan:
	for lba := int64(16); lba < 16+64; lba++ {
		if _, err := i.f.ReadAt(buf, lba*sectorSize); err != nil {
			return fmt.Errorf("lettura descrittori ISO: %w", err)
		}
		switch buf[0] {
		case 1:
			primary = append([]byte(nil), buf...)
		case 2:
			esc := string(buf[88:91])
			if esc == "%/@" || esc == "%/C" || esc == "%/E" {
				supplementary = append([]byte(nil), buf...)
			}
		case 255:
			break scan
		}
	}
	desc := primary
	if supplementary != nil {
		desc = supplementary
		i.joliet = true
	}
	if desc == nil {
		return errors.New("immagine non ISO9660: descrittore di volume assente")
	}
	if bs := binary.LittleEndian.Uint16(desc[128:130]); bs > 0 {
		i.block = uint32(bs)
	}
	if i.joliet {
		i.volumeID = strings.TrimSpace(strings.TrimRight(decodeJoliet(desc[40:72]), "\x00"))
	} else {
		i.volumeID = strings.TrimSpace(string(desc[40:72]))
	}
	root, err := i.parseRecord(desc[156:])
	if err != nil {
		return fmt.Errorf("directory radice: %w", err)
	}
	if !root.isDir {
		return errors.New("directory radice non valida")
	}
	i.root = root
	return nil
}

func (i *ISO) walk() error {
	seen := make(map[uint32]bool)
	var walkDir func(prefix string, e entry, depth int) error
	walkDir = func(prefix string, e entry, depth int) error {
		if depth > 16 {
			return errors.New("ISO: annidamento directory eccessivo")
		}
		if seen[e.extent] {
			return nil
		}
		seen[e.extent] = true

		data := make([]byte, e.size)
		if _, err := i.f.ReadAt(data, int64(e.extent)*int64(i.block)); err != nil {
			return fmt.Errorf("lettura directory %q: %w", prefix, err)
		}
		entries, err := i.parseDir(data)
		if err != nil {
			return fmt.Errorf("directory %q: %w", prefix, err)
		}
		for _, de := range entries {
			full := de.name
			if prefix != "" {
				full = prefix + "/" + de.name
			}
			if de.isDir {
				if err := walkDir(full, de.entry, depth+1); err != nil {
					return err
				}
				continue
			}
			key := strings.ToLower(full)
			i.files[key] = de.entry
			i.names[key] = full
		}
		return nil
	}
	return walkDir("", i.root, 0)
}

type dirEntry struct {
	name string
	entry
}

// parseDir decodes the directory records of one directory extent. Records
// never cross a sector boundary; a zero length byte marks the padding.
func (i *ISO) parseDir(data []byte) ([]dirEntry, error) {
	var out []dirEntry
	for off := 0; off < len(data); {
		length := int(data[off])
		if length == 0 {
			off = (off/int(i.block) + 1) * int(i.block)
			continue
		}
		if off+length > len(data) {
			return nil, fmt.Errorf("record da %d byte oltre la fine della directory", length)
		}
		rec := data[off : off+length]
		off += length

		nameLen := int(rec[32])
		if nameLen == 0 || 33+nameLen > len(rec) {
			continue
		}
		id := rec[33 : 33+nameLen]
		if nameLen == 1 && (id[0] == 0x00 || id[0] == 0x01) {
			continue // "." e ".."
		}
		name := i.decodeName(id)
		if name == "" {
			continue
		}
		e, err := i.parseRecord(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, dirEntry{name: name, entry: e})
	}
	return out, nil
}

// parseRecord decodes the fixed part of a directory record.
func (i *ISO) parseRecord(rec []byte) (entry, error) {
	if len(rec) < 34 {
		return entry{}, fmt.Errorf("record directory troppo corto: %d byte", len(rec))
	}
	return entry{
		extent: binary.LittleEndian.Uint32(rec[2:6]),
		size:   binary.LittleEndian.Uint32(rec[10:14]),
		isDir:  rec[25]&0x02 != 0,
	}, nil
}

// decodeName converts a file identifier to a readable name.
func (i *ISO) decodeName(id []byte) string {
	if len(id) == 1 && (id[0] == 0x00 || id[0] == 0x01) {
		return "" // "." e ".."
	}
	var name string
	if i.joliet {
		name = decodeJoliet(id)
	} else {
		name = string(id)
	}
	if idx := strings.LastIndexByte(name, ';'); idx > 0 {
		name = name[:idx]
	}
	name = strings.TrimSuffix(name, ".")
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

// decodeJoliet converts a UCS-2 big-endian identifier to a Go string.
func decodeJoliet(id []byte) string {
	if len(id)%2 != 0 {
		id = id[:len(id)-1]
	}
	units := make([]uint16, 0, len(id)/2)
	for k := 0; k+1 < len(id); k += 2 {
		units = append(units, binary.BigEndian.Uint16(id[k:k+2]))
	}
	return string(utf16.Decode(units))
}
