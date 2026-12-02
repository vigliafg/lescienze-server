// Package isobuild writes a minimal ISO 9660 level 3 image with a Joliet
// tree. It is intentionally small: the archive only needs one directory
// (ARTICOLI) and flat PDF files, and the Le Scienze server reads both the
// primary and the Joliet descriptors.
package isobuild

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	sectorSize      = 2048
	metadataSectors = 512 // 1 MiB reserved for descriptors, path tables and directories
)

// File is one file to write. Name is the Joliet name (normally lowercase,
// without the ISO ";1" version suffix). Open must return a reader over the
// file contents; it is called once, while the image is written.
type File struct {
	Name string
	Size int64
	Open func() (io.ReadSeekCloser, error)
}

// Create writes an ISO 9660/Joliet image at path containing every file in
// files, all inside the /ARTICOLI directory.
func Create(path string, files []File) error {
	return CreateWithProgress(path, files, nil)
}

// CreateWithProgress is Create with an optional callback invoked after each
// file has been copied.
func CreateWithProgress(path string, files []File, progress func(done, total int)) error {
	if len(files) == 0 {
		return errors.New("nessun file da scrivere")
	}
	if err := validate(files); err != nil {
		return err
	}

	// Deterministic order: the primary tree is sorted by the uppercase ISO
	// identifier, the Joliet tree by the original name.
	sorted := append([]File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool {
		return strings.ToUpper(sorted[i].Name) < strings.ToUpper(sorted[j].Name)
	})

	date := recordingDate(time.Now().UTC())

	// Placeholder directories give the exact byte sizes: directory record
	// lengths do not depend on the extent values.
	primPlaceholder, err := buildDirectories(sorted, false, date, nil, 0, 0, 0)
	if err != nil {
		return err
	}
	jolPlaceholder, err := buildDirectories(sorted, true, date, nil, 0, 0, 0)
	if err != nil {
		return err
	}

	const (
		pvdSector    = 16
		svdSector    = 17
		termSector   = 18
		primLPath    = 19
		primMPath    = 20
		jolLPath     = 21
		jolMPath     = 22
		primRootDir  = 23
		primArtStart = 24
	)
	primArtSectors := uint32((len(primPlaceholder) - sectorSize) / sectorSize)
	jolRootDir := primArtStart + primArtSectors
	jolArtStart := jolRootDir + 1
	jolArtSectors := uint32((len(jolPlaceholder) - sectorSize) / sectorSize)
	metaEnd := jolArtStart + jolArtSectors
	if metaEnd > metadataSectors {
		return fmt.Errorf("metadati ISO troppo grandi: %d settori (massimo %d)", metaEnd, metadataSectors)
	}

	// File data starts after the metadata area.
	dataStart := uint32(metadataSectors)
	next := dataStart
	extents := make([]uint32, len(sorted))
	for i, f := range sorted {
		extents[i] = next
		next += uint32((f.Size + sectorSize - 1) / sectorSize)
	}
	totalSectors := next

	// Final directories with the real extents.
	primDir, err := buildDirectories(sorted, false, date, extents, primRootDir, primArtStart, uint32(len(primPlaceholder)-sectorSize))
	if err != nil {
		return err
	}
	jolDir, err := buildDirectories(sorted, true, date, extents, jolRootDir, jolArtStart, uint32(len(jolPlaceholder)-sectorSize))
	if err != nil {
		return err
	}
	if len(primDir) != len(primPlaceholder) || len(jolDir) != len(jolPlaceholder) {
		return errors.New("internal: dimensione directory non deterministica")
	}

	primRootRecord := recordBytes([]byte{0}, primRootDir, sectorSize, true, date)
	jolRootRecord := recordBytes([]byte{0}, jolRootDir, sectorSize, true, date)

	primPath := pathTable([]pathEntry{
		{name: []byte{0}, extent: primRootDir, parent: 1},
		{name: []byte("ARTICOLI"), extent: primArtStart, parent: 1},
	}, true)
	primPathM := pathTable([]pathEntry{
		{name: []byte{0}, extent: primRootDir, parent: 1},
		{name: []byte("ARTICOLI"), extent: primArtStart, parent: 1},
	}, false)
	jolPath := pathTable([]pathEntry{
		{name: []byte{0}, extent: jolRootDir, parent: 1},
		{name: utf16Bytes("ARTICOLI"), extent: jolArtStart, parent: 1},
	}, true)
	jolPathM := pathTable([]pathEntry{
		{name: []byte{0}, extent: jolRootDir, parent: 1},
		{name: utf16Bytes("ARTICOLI"), extent: jolArtStart, parent: 1},
	}, false)

	pvd := volumeDescriptor(false, totalSectors, uint32(len(primPath)), primLPath, primMPath, primRootRecord, date)
	svd := volumeDescriptor(true, totalSectors, uint32(len(jolPath)), jolLPath, jolMPath, jolRootRecord, date)

	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := out.Truncate(int64(totalSectors) * sectorSize); err != nil {
		return err
	}

	putAt := func(sector uint32, data []byte) error {
		_, err := out.WriteAt(padSector(data), int64(sector)*sectorSize)
		return err
	}
	if err := putAt(pvdSector, pvd); err != nil {
		return err
	}
	if err := putAt(svdSector, svd); err != nil {
		return err
	}
	if err := putAt(termSector, terminator()); err != nil {
		return err
	}
	if err := putAt(primLPath, primPath); err != nil {
		return err
	}
	if err := putAt(primMPath, primPathM); err != nil {
		return err
	}
	if err := putAt(jolLPath, jolPath); err != nil {
		return err
	}
	if err := putAt(jolMPath, jolPathM); err != nil {
		return err
	}
	if err := putAt(primRootDir, primDir[:sectorSize]); err != nil {
		return err
	}
	if err := putAt(primArtStart, primDir[sectorSize:]); err != nil {
		return err
	}
	if err := putAt(jolRootDir, jolDir[:sectorSize]); err != nil {
		return err
	}
	if err := putAt(jolArtStart, jolDir[sectorSize:]); err != nil {
		return err
	}

	// Copy the file contents.
	buf := make([]byte, 1024*1024)
	for i, f := range sorted {
		offset := int64(extents[i]) * sectorSize
		if _, err := out.Seek(offset, io.SeekStart); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		src, err := f.Open()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		n, err := io.CopyBuffer(out, src, buf)
		cerr := src.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		if cerr != nil {
			return fmt.Errorf("%s: %w", f.Name, cerr)
		}
		if n != f.Size {
			return fmt.Errorf("%s: letti %d byte, attesi %d", f.Name, n, f.Size)
		}
		if progress != nil {
			progress(i+1, len(sorted))
		}
	}
	return out.Close()
}

func validate(files []File) error {
	for _, f := range files {
		if f.Name == "" || strings.ContainsAny(f.Name, "/\\") {
			return fmt.Errorf("nome file non valido: %q", f.Name)
		}
		if f.Size < 0 {
			return fmt.Errorf("%s: dimensione negativa", f.Name)
		}
		if f.Open == nil {
			return fmt.Errorf("%s: sorgente mancante", f.Name)
		}
		if len(f.Name) > 207 {
			return fmt.Errorf("%s: nome troppo lungo", f.Name)
		}
	}
	return nil
}

type pathEntry struct {
	name   []byte
	extent uint32
	parent uint16
}

func pathTable(entries []pathEntry, little bool) []byte {
	var out []byte
	for _, e := range entries {
		l := 8 + len(e.name)
		if l%2 != 0 {
			l++
		}
		b := make([]byte, l)
		b[0] = byte(len(e.name))
		if little {
			binary.LittleEndian.PutUint32(b[2:6], e.extent)
			binary.LittleEndian.PutUint16(b[6:8], e.parent)
		} else {
			binary.BigEndian.PutUint32(b[2:6], e.extent)
			binary.BigEndian.PutUint16(b[6:8], e.parent)
		}
		copy(b[8:], e.name)
		out = append(out, b...)
	}
	return out
}

// buildDirectories returns the root directory sector followed by the
// ARTICOLI directory. extents may be nil while measuring.
func buildDirectories(files []File, joliet bool, date [7]byte, extents []uint32, rootExtent, artExtent uint32, artSize uint32) ([]byte, error) {
	var rootRecords [][]byte
	rootRecords = append(rootRecords,
		recordBytes([]byte{0}, rootExtent, sectorSize, true, date),
		recordBytes([]byte{1}, rootExtent, sectorSize, true, date),
		recordFor("ARTICOLI", artExtent, artSize, true, date, joliet),
	)
	var artRecords [][]byte
	artRecords = append(artRecords,
		recordBytes([]byte{0}, artExtent, artSize, true, date),
		recordBytes([]byte{1}, rootExtent, sectorSize, true, date),
	)
	for i, f := range files {
		var ext uint32
		if extents != nil {
			ext = extents[i]
		}
		artRecords = append(artRecords, recordFor(f.Name, ext, uint32(f.Size), false, date, joliet))
	}
	root := packRecords(rootRecords)
	art := packRecords(artRecords)
	if len(root) != sectorSize {
		return nil, errors.New("la directory radice deve occupare un settore")
	}
	return append(root, art...), nil
}

// packRecords packs directory records, inserting zero padding when a record
// would cross a sector boundary, and pads the result to a sector.
func packRecords(records [][]byte) []byte {
	var out []byte
	for _, r := range records {
		if len(r) > sectorSize {
			continue
		}
		if len(out)%sectorSize+len(r) > sectorSize {
			out = append(out, make([]byte, sectorSize-len(out)%sectorSize)...)
		}
		out = append(out, r...)
	}
	if rem := len(out) % sectorSize; rem != 0 {
		out = append(out, make([]byte, sectorSize-rem)...)
	}
	return out
}

func recordFor(name string, extent, size uint32, isDir bool, date [7]byte, joliet bool) []byte {
	var id []byte
	if name == "" {
		id = []byte{0}
	} else if joliet {
		id = utf16Bytes(name)
	} else {
		id = []byte(strings.ToUpper(name) + ";1")
	}
	return recordBytes(id, extent, size, isDir, date)
}

func recordBytes(name []byte, extent, size uint32, isDir bool, date [7]byte) []byte {
	l := 33 + len(name)
	if l%2 != 0 {
		l++
	}
	b := make([]byte, l)
	b[0] = byte(l)
	b[1] = 0
	putBoth32(b[2:10], extent)
	putBoth32(b[10:18], size)
	copy(b[18:25], date[:])
	if isDir {
		b[25] = 0x02
	}
	putBoth16(b[28:32], 1)
	b[32] = byte(len(name))
	copy(b[33:], name)
	return b
}

func volumeDescriptor(joliet bool, totalSectors, pathSize, lPath, mPath uint32, root []byte, date [7]byte) []byte {
	b := make([]byte, sectorSize)
	if joliet {
		b[0] = 2
	} else {
		b[0] = 1
	}
	copy(b[1:6], "CD001")
	b[6] = 1
	if joliet {
		// UCS-2 level 3 escape sequences.
		copy(b[88:91], "%/E")
		copy(b[8:40], padBytes([]byte("LESCIENZE"), 32))
		copy(b[40:72], utf16Padded("LESCIENZE", 32))
	} else {
		copy(b[8:40], padBytes([]byte("LESCIENZE"), 32))
		copy(b[40:72], padBytes([]byte("LESCIENZE_COMPLETO"), 32))
	}
	putBoth32(b[80:88], totalSectors)
	putBoth16(b[120:124], 1)
	putBoth16(b[124:128], 1)
	putBoth16(b[128:132], sectorSize)
	putBoth32(b[132:140], pathSize)
	binary.LittleEndian.PutUint32(b[140:144], lPath)
	binary.BigEndian.PutUint32(b[148:152], mPath)
	copy(b[156:190], root)
	copy(b[190:318], padBytes([]byte("LESCIENZE"), 128))
	copy(b[318:446], padBytes([]byte("LESCIENZE"), 128))
	copy(b[446:574], padBytes([]byte("unifica-iso"), 128))
	copy(b[574:702], padBytes([]byte("unifica-iso 0.1.0"), 128))
	copy(b[702:739], padBytes(nil, 37))
	copy(b[739:776], padBytes(nil, 37))
	copy(b[776:813], padBytes(nil, 37))
	copy(b[813:830], volumeDate(time.Now().UTC()))
	copy(b[830:847], volumeDate(time.Now().UTC()))
	copy(b[847:864], zeroDate())
	copy(b[864:881], zeroDate())
	b[881] = 1
	return b
}

func terminator() []byte {
	b := make([]byte, sectorSize)
	b[0] = 255
	copy(b[1:6], "CD001")
	b[6] = 1
	return b
}

func padSector(b []byte) []byte {
	if rem := len(b) % sectorSize; rem != 0 {
		b = append(b, make([]byte, sectorSize-rem)...)
	}
	return b
}

func padBytes(b []byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = ' '
	}
	copy(out, b)
	return out
}

func utf16Bytes(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, len(units)*2)
	for i, u := range units {
		binary.BigEndian.PutUint16(out[i*2:], u)
	}
	return out
}

func utf16Padded(s string, n int) []byte {
	out := make([]byte, n)
	for i := 0; i+1 < n; i += 2 {
		binary.BigEndian.PutUint16(out[i:], ' ')
	}
	copy(out, utf16Bytes(s))
	return out
}

func putBoth16(b []byte, v uint16) {
	binary.LittleEndian.PutUint16(b[0:2], v)
	binary.BigEndian.PutUint16(b[2:4], v)
}

func putBoth32(b []byte, v uint32) {
	binary.LittleEndian.PutUint32(b[0:4], v)
	binary.BigEndian.PutUint32(b[4:8], v)
}

func recordingDate(t time.Time) [7]byte {
	return [7]byte{
		byte(t.Year() - 1900), byte(t.Month()), byte(t.Day()),
		byte(t.Hour()), byte(t.Minute()), byte(t.Second()), 0,
	}
}

func volumeDate(t time.Time) []byte {
	return []byte(t.Format("20060102150405") + "00" + "\x00")
}

func zeroDate() []byte {
	return []byte("0000000000000000\x00")
}
