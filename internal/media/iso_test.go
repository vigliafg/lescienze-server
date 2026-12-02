package media

import (
	"encoding/binary"
	"io"
	"os"
	"strings"
	"testing"
	"unicode/utf16"

	"lescienze/internal/db"
)

func TestDecodeName(t *testing.T) {
	joliet := &ISO{joliet: true}

	id := utf16BE("Perché è così.pdf")
	if got := joliet.decodeName(id); got != "Perché è così.pdf" {
		t.Errorf("Joliet: atteso %q, ottenuto %q", "Perché è così.pdf", got)
	}
	if got := joliet.decodeName(utf16BE("LETTO.TXT;1")); got != "LETTO.TXT" {
		t.Errorf("versione non rimossa: %q", got)
	}

	plain := &ISO{}
	if got := plain.decodeName([]byte("ARTICOLO.PDF;1")); got != "ARTICOLO.PDF" {
		t.Errorf("ISO9660: atteso ARTICOLO.PDF, ottenuto %q", got)
	}
	if got := plain.decodeName([]byte{0x00}); got != "" {
		t.Errorf("voce '.' non ignorata: %q", got)
	}
	if got := plain.decodeName([]byte{0x01}); got != "" {
		t.Errorf("voce '..' non ignorata: %q", got)
	}
}

func TestParseDir(t *testing.T) {
	iso := &ISO{block: 2048, joliet: false}
	file := makeRecord([]byte("HELLO.TXT;1"), 100, 1234, false)
	dir := makeRecord([]byte("SUB"), 200, 2048, true)
	pad := make([]byte, 2048-len(file)-len(dir))
	data := append(append(append([]byte{}, file...), dir...), pad...)

	entries, err := iso.parseDir(data)
	if err != nil {
		t.Fatalf("parseDir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("attese 2 voci, ottenute %d", len(entries))
	}
	if entries[0].name != "HELLO.TXT" || entries[0].extent != 100 || entries[0].size != 1234 {
		t.Errorf("file decodificato male: %+v", entries[0])
	}
	if entries[1].name != "SUB" || !entries[1].isDir {
		t.Errorf("directory decodificata male: %+v", entries[1])
	}
}

func TestParseDirRejectsOverflow(t *testing.T) {
	iso := &ISO{block: 2048}
	bad := make([]byte, 40)
	bad[0] = 200 // record più lungo del buffer
	bad[32] = 1
	bad[33] = 'x'
	if _, err := iso.parseDir(bad); err == nil {
		t.Fatal("atteso errore per record oltre la fine della directory")
	}
}

// TestOpenRealISO runs against the merged image when LESCIENZE_ISO is set.
func TestOpenRealISO(t *testing.T) {
	path := os.Getenv("LESCIENZE_ISO")
	if path == "" {
		t.Skip("LESCIENZE_ISO non impostato")
	}
	iso, err := OpenISO(path)
	if err != nil {
		t.Fatal(err)
	}
	defer iso.Close()

	t.Logf("volume=%q joliet=%v file=%d", iso.VolumeID(), iso.Joliet(), iso.Count())
	if !iso.Joliet() {
		t.Error("atteso albero Joliet")
	}
	if iso.Count() < 4576 {
		t.Errorf("attesi almeno 4576 file, trovati %d", iso.Count())
	}

	paths := iso.Paths()
	found := false
	for _, p := range paths {
		if strings.EqualFold(p, "articoli/2002_411_7.pdf") {
			found = true
			break
		}
	}
	if !found {
		t.Error("articoli/2002_411_7.pdf assente dall'ISO")
	}

	for _, name := range []string{"2002_411_7.pdf", "articoli/2002_411_7.pdf"} {
		r, size, err := iso.Open(name)
		if err != nil {
			t.Fatalf("Open(%q): %v", name, err)
		}
		if size < 1024 {
			t.Errorf("%q: dimensione sospetta %d", name, size)
		}
		head := make([]byte, 5)
		if _, err := io.ReadFull(r, head); err != nil {
			t.Fatalf("%q: lettura: %v", name, err)
		}
		if string(head) != "%PDF-" {
			t.Errorf("%q: firma PDF inattesa %q", name, head)
		}
		// Seek to the end through the section reader, as Range requests do.
		if _, err := r.Seek(-6, io.SeekEnd); err != nil {
			t.Fatalf("%q: seek: %v", name, err)
		}
		tail := make([]byte, 6)
		if _, err := io.ReadFull(r, tail); err != nil {
			t.Fatalf("%q: lettura coda: %v", name, err)
		}
		if !strings.Contains(string(tail), "EOF") {
			t.Logf("%q: coda %q (non tutti i PDF terminano con EOF)", name, tail)
		}
		r.Close()
	}

	if _, _, err := iso.Open("non_esiste.pdf"); err == nil {
		t.Error("atteso errore su file inesistente")
	}
}

// TestISONamesMatchDB verifies that every file referenced by the database is
// present in the image. It needs both LESCIENZE_ISO and LESCIENZE_DB.
func TestISONamesMatchDB(t *testing.T) {
	isoPath, dbPath := os.Getenv("LESCIENZE_ISO"), os.Getenv("LESCIENZE_DB")
	if isoPath == "" || dbPath == "" {
		t.Skip("LESCIENZE_ISO o LESCIENZE_DB non impostati")
	}
	iso, err := OpenISO(isoPath)
	if err != nil {
		t.Fatal(err)
	}
	defer iso.Close()

	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	rows, err := store.DB().Query(`SELECT file FROM articles WHERE file <> ''`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	total, missing := 0, 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		total++
		if _, _, err := iso.Open(name); err != nil {
			missing++
			if missing <= 10 {
				t.Errorf("assente dall'ISO: %s", name)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("verificati %d PDF, mancanti %d", total, missing)
	if total != 4576 {
		t.Errorf("attesi 4576 PDF nel database, trovati %d", total)
	}
	if missing != 0 {
		t.Fatalf("%d PDF mancanti dall'immagine", missing)
	}
}

// makeRecord builds a minimal ISO9660 directory record for tests.
func makeRecord(id []byte, extent, size uint32, isDir bool) []byte {
	length := 33 + len(id)
	if length%2 != 0 {
		length++
	}
	rec := make([]byte, length)
	rec[0] = byte(length)
	binary.LittleEndian.PutUint32(rec[2:], extent)
	binary.BigEndian.PutUint32(rec[6:], extent)
	binary.LittleEndian.PutUint32(rec[10:], size)
	binary.BigEndian.PutUint32(rec[14:], size)
	if isDir {
		rec[25] = 0x02
	}
	rec[32] = byte(len(id))
	copy(rec[33:], id)
	return rec
}

func utf16BE(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(units)*2)
	for _, u := range units {
		out = binary.BigEndian.AppendUint16(out, u)
	}
	return out
}
