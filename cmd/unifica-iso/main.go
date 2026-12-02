// Command unifica-iso merges the PDFs of the two original Le Scienze DVDs
// into a single ISO 9660/Joliet image usable by the Le Scienze server.
package main

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"lescienze/internal/isobuild"
	"lescienze/internal/media"
)

const expectedPDFs = 4576

var version = "0.1.0"

type fileEntry struct {
	name   string // original Joliet name, e.g. "1968_000_1.pdf"
	size   int64
	open   func() (io.ReadSeekCloser, error)
	source string
}

func main() {
	var (
		forza    = flag.Bool("forza", false, "sovrascrive l'ISO di uscita")
		verifica = flag.Bool("verifica", false, "verifica un'ISO già creata")
		md5sums  = flag.Bool("md5", true, "verifica gli MD5 durante --verifica")
		manifest = flag.String("manifest", "", "file MD5SUMS-PDF (default: accanto al programma)")
		quiet    = flag.Bool("quiet", false, "riduce l'output")
		showVer  = flag.Bool("version", false, "stampa la versione")
	)
	flag.Parse()

	if *showVer {
		fmt.Printf("unifica-iso %s\n", version)
		return
	}

	if *verifica {
		args := flag.Args()
		if len(args) != 1 {
			usage()
			os.Exit(1)
		}
		if err := verify(args[0], *manifest, *md5sums, *quiet); err != nil {
			fmt.Fprintf(os.Stderr, "errore: %v\n", err)
			os.Exit(2)
		}
		return
	}

	args := flag.Args()
	if len(args) < 2 || len(args) > 3 {
		usage()
		os.Exit(1)
	}
	out := "LESCIENZE_COMPLETO.iso"
	if len(args) == 3 {
		out = args[2]
	}
	if err := run(args[0], args[1], out, *forza, *quiet); err != nil {
		fmt.Fprintf(os.Stderr, "errore: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Uso:
  unifica-iso [opzioni] LESCIENZE1.iso LESCIENZE2.iso [LESCIENZE_COMPLETO.iso]
  unifica-iso --verifica LESCIENZE_COMPLETO.iso

Opzioni:
  -forza        sovrascrive l'ISO di uscita
  -verifica     verifica un'ISO già creata
  -md5          verifica gli MD5 con il manifest (default true)
  -manifest F   file MD5SUMS-PDF (default: accanto al programma)
  -quiet        riduce l'output
  -version      stampa la versione
`)
}

func run(src1, src2, out string, forza, quiet bool) error {
	if _, err := os.Stat(out); err == nil && !forza {
		return fmt.Errorf("%s esiste già; usa -forza per sostituirlo", out)
	}

	entries := make(map[string]fileEntry)
	labels := []string{}
	for _, src := range []string{src1, src2} {
		found, label, err := scanSource(src)
		if err != nil {
			return err
		}
		labels = append(labels, label)
		if !quiet {
			fmt.Printf("%s: %d PDF\n", label, len(found))
		}
		for _, e := range found {
			key := strings.ToLower(e.name)
			if old, ok := entries[key]; ok {
				same, err := sameContent(old, e)
				if err != nil {
					return err
				}
				if !same {
					return fmt.Errorf("file duplicato con contenuto diverso: %s (%s e %s)", e.name, old.source, e.source)
				}
				continue
			}
			entries[key] = e
		}
	}

	files := make([]isobuild.File, 0, len(entries))
	var total int64
	for _, e := range entries {
		files = append(files, isobuild.File{Name: e.name, Size: e.size, Open: e.open})
		total += e.size
	}
	sort.Slice(files, func(i, j int) bool {
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})

	if !quiet {
		fmt.Printf("Totale: %d PDF (%d byte, %s)\n", len(files), total, formatBytes(total))
		fmt.Printf("Scrittura: %s\n", out)
	}
	err := isobuild.CreateWithProgress(out, files, func(done, n int) {
		if quiet {
			return
		}
		if done == n || done%100 == 0 {
			fmt.Printf("  %d/%d PDF\n", done, n)
		}
	})
	if err != nil {
		os.Remove(out)
		return err
	}
	if err := verify(out, "", false, quiet); err != nil {
		return fmt.Errorf("verifica fallita: %w", err)
	}
	if !quiet {
		fmt.Printf("Fatto: %s (%s)\n", out, formatBytes(total))
	}
	return nil
}

func scanSource(src string) ([]fileEntry, string, error) {
	st, err := os.Stat(src)
	if err != nil {
		return nil, src, fmt.Errorf("%s: %w", src, err)
	}
	if st.IsDir() {
		return scanDir(src)
	}
	iso, err := media.OpenISO(src)
	if err != nil {
		return nil, src, fmt.Errorf("%s: %w", src, err)
	}
	// The ISO stays open for the whole run; the process exits afterwards.
	var out []fileEntry
	for _, p := range iso.Paths() {
		low := strings.ToLower(strings.TrimPrefix(p, "/"))
		if !strings.HasPrefix(low, "articoli/") || !strings.HasSuffix(low, ".pdf") {
			continue
		}
		name := path.Base(p)
		r, size, err := iso.Open(p)
		if err != nil {
			iso.Close()
			return nil, src, fmt.Errorf("%s: %w", p, err)
		}
		r.Close()
		p := p
		out = append(out, fileEntry{
			name: name, size: size, source: src,
			open: func() (io.ReadSeekCloser, error) { r, _, err := iso.Open(p); return r, err },
		})
	}
	if len(out) == 0 {
		iso.Close()
		return nil, src, fmt.Errorf("%s: nessun PDF in /articoli", src)
	}
	return out, src, nil
}

func scanDir(root string) ([]fileEntry, string, error) {
	dir := root
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, root, err
	}
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), "articoli") {
			dir = filepath.Join(root, e.Name())
			break
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, root, err
	}
	var out []fileEntry
	for _, de := range files {
		if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".pdf") {
			continue
		}
		info, err := de.Info()
		if err != nil {
			return nil, root, err
		}
		full := filepath.Join(dir, de.Name())
		out = append(out, fileEntry{
			name: de.Name(), size: info.Size(), source: root,
			open: func() (io.ReadSeekCloser, error) { return os.Open(full) },
		})
	}
	if len(out) == 0 {
		return nil, root, fmt.Errorf("%s: nessun PDF trovato", root)
	}
	return out, root, nil
}

func sameContent(a, b fileEntry) (bool, error) {
	if a.size != b.size {
		return false, nil
	}
	ha, err := hashEntry(a)
	if err != nil {
		return false, err
	}
	hb, err := hashEntry(b)
	if err != nil {
		return false, err
	}
	return ha == hb, nil
}

func hashEntry(e fileEntry) (string, error) {
	r, err := e.open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	h := md5.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verify(isoPath, manifest string, checkMD5, quiet bool) error {
	iso, err := media.OpenISO(isoPath)
	if err != nil {
		return err
	}
	defer iso.Close()

	found := map[string]int64{}
	for _, p := range iso.Paths() {
		low := strings.ToLower(strings.TrimPrefix(p, "/"))
		if !strings.HasPrefix(low, "articoli/") || !strings.HasSuffix(low, ".pdf") {
			continue
		}
		r, size, err := iso.Open(p)
		if err != nil {
			return err
		}
		r.Close()
		found[strings.ToLower(path.Base(p))] = size
	}
	if !quiet {
		fmt.Printf("PDF trovati: %d\n", len(found))
	}
	if len(found) != expectedPDFs {
		return fmt.Errorf("attesi %d PDF, trovati %d", expectedPDFs, len(found))
	}
	if manifest == "" {
		manifest = defaultManifest()
	}
	if manifest == "" {
		if !quiet {
			fmt.Println("Manifest non trovato: verifica solo conteggio e dimensioni.")
		}
		return nil
	}
	if checkMD5 {
		if err := verifyManifest(iso, manifest, quiet); err != nil {
			return err
		}
	}
	return nil
}

func defaultManifest() string {
	candidates := []string{"MD5SUMS-PDF", "manifest/MD5SUMS-PDF"}
	if exe, err := os.Executable(); err == nil {
		base := filepath.Dir(exe)
		for _, n := range candidates {
			p := filepath.Join(base, n)
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func verifyManifest(iso *media.ISO, manifest string, quiet bool) error {
	f, err := os.Open(manifest)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	checked := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		want := strings.ToLower(parts[0])
		name := strings.ToLower(strings.TrimPrefix(parts[len(parts)-1], "*"))
		r, _, err := iso.Open("articoli/" + name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		h := md5.New()
		_, err = io.Copy(h, r)
		r.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		got := hex.EncodeToString(h.Sum(nil))
		if got != want {
			return fmt.Errorf("%s: MD5 %s, atteso %s", name, got, want)
		}
		checked++
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if checked != expectedPDFs {
		return fmt.Errorf("manifest: %d voci, attese %d", checked, expectedPDFs)
	}
	if !quiet {
		fmt.Printf("MD5: OK (%d file)\n", checked)
	}
	return nil
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
