// Command prepara-archivio extracts the original 2010 database and covers
// from the first Le Scienze DVD and converts them into the files used by the
// Le Scienze server.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"lescienze/internal/db"
	"lescienze/internal/dbconvert"
	"lescienze/internal/innoextract"
	"lescienze/internal/media"
)

var version = "0.1.0"

func main() {
	var (
		outDir  = flag.String("out", ".", "cartella di uscita (data/library.db e copertine/)")
		forza   = flag.Bool("forza", false, "sovrascrive data/library.db e copertine/")
		workDir = flag.String("workdir", "", "cartella di lavoro (default: temporanea)")
		appDir  = flag.String("app-dir", "", "cartella 'app' già estratta (salta innoextract)")
		inoPath = flag.String("innoextract", "", "percorso di innoextract")
		quiet   = flag.Bool("quiet", false, "riduce l'output")
		showVer = flag.Bool("version", false, "stampa la versione")
	)
	flag.Parse()
	if *showVer {
		fmt.Printf("prepara-archivio %s\n", version)
		return
	}
	args := flag.Args()
	if len(args) < 1 || len(args) > 2 {
		usage()
		os.Exit(1)
	}
	iso1 := args[0]
	iso2 := ""
	if len(args) == 2 {
		iso2 = args[1]
	}
	if err := run(iso1, iso2, *outDir, *forza, *workDir, *appDir, *inoPath, *quiet); err != nil {
		fmt.Fprintf(os.Stderr, "errore: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Uso:
  prepara-archivio [opzioni] LESCIENZE1.iso [LESCIENZE2.iso]

Produce:
  data/library.db    database normalizzato per il server
  copertine/         501 copertine

Opzioni:
  -out DIR          cartella di uscita (default: .)
  -forza            sovrascrive i file esistenti
  -workdir DIR      cartella di lavoro (default: temporanea)
  -app-dir DIR      usa un'estrazione già pronta (salta innoextract)
  -innoextract FILE percorso di innoextract
  -quiet            riduce l'output
  -version          stampa la versione
`)
}

func run(iso1, iso2, outDir string, forza bool, workDir, appDir, inoPath string, quiet bool) error {
	outDB := filepath.Join(outDir, "data", "library.db")
	outCovers := filepath.Join(outDir, "copertine")
	if !forza {
		if _, err := os.Stat(outDB); err == nil {
			return fmt.Errorf("%s esiste già; usa -forza per sostituirlo", outDB)
		}
	}
	if err := os.MkdirAll(filepath.Dir(outDB), 0o755); err != nil {
		return err
	}

	iso, err := media.OpenISO(iso1)
	if err != nil {
		return err
	}
	defer iso.Close()

	// Find or extract the original application directory.
	if appDir == "" {
		tmp := workDir
		cleanup := false
		if tmp == "" {
			tmp, err = os.MkdirTemp("", "lescienze-prepara-")
			if err != nil {
				return err
			}
			cleanup = true
		}
		if cleanup {
			defer os.RemoveAll(tmp)
		}
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return err
		}
		setup := filepath.Join(tmp, "setup.exe")
		if err := extractFile(iso, "setup.exe", setup); err != nil {
			return err
		}
		bin, err := innoextract.Find(inoPath)
		if err != nil {
			return err
		}
		if !quiet {
			fmt.Printf("Estrazione installer con %s\n", bin)
		}
		extractDir := filepath.Join(tmp, "extract")
		if err := innoextract.Extract(bin, setup, extractDir); err != nil {
			return err
		}
		appDir, err = findAppDir(extractDir)
		if err != nil {
			return err
		}
	}

	if _, err := os.Stat(filepath.Join(appDir, "data", "LeScienze.db")); err != nil {
		if found, ferr := findAppDir(appDir); ferr == nil {
			appDir = found
		}
	}
	srcDB := filepath.Join(appDir, "data", "LeScienze.db")
	srcCovers := filepath.Join(appDir, "copertine")
	if _, err := os.Stat(srcDB); err != nil {
		return fmt.Errorf("database originale non trovato in %s: %w", appDir, err)
	}

	if !quiet {
		fmt.Printf("Sorgente DB: %s\n", srcDB)
	}
	sizes1 := scanSizes(iso)
	if !quiet {
		fmt.Printf("%s: %d PDF\n", filepath.Base(iso1), len(sizes1))
	}
	sizes2 := map[string]int64{}
	if iso2 != "" {
		iso2h, err := media.OpenISO(iso2)
		if err != nil {
			return err
		}
		defer iso2h.Close()
		sizes2 = scanSizes(iso2h)
		if !quiet {
			fmt.Printf("%s: %d PDF\n", filepath.Base(iso2), len(sizes2))
		}
	}

	if !quiet {
		fmt.Println("Conversione database...")
	}
	stats, err := dbconvert.Convert(context.Background(), dbconvert.Options{
		SourceDB:  srcDB,
		CoversDir: srcCovers,
		OutDB:     outDB,
		OutCovers: outCovers,
		ISO1Name:  filepath.Base(iso1),
		ISO2Name:  filepath.Base(iso2),
		ISO1Sizes: sizes1,
		ISO2Sizes: sizes2,
		Progress: func(done, total int) {
			if !quiet {
				fmt.Printf("  ... %d articoli\n", done)
			}
		},
	})
	if err != nil {
		os.Remove(outDB)
		return err
	}

	// Verify the generated database with the same reader used by the server.
	store, err := db.Open(outDB)
	if err != nil {
		return fmt.Errorf("verifica database: %w", err)
	}
	st, err := store.Stats(context.Background())
	store.Close()
	if err != nil {
		return fmt.Errorf("verifica database: %w", err)
	}
	if !quiet {
		fmt.Printf("Database: %s\n", outDB)
		fmt.Printf("  articoli:   %d\n", st.Articles)
		fmt.Printf("  numeri:     %d\n", st.Issues)
		fmt.Printf("  autori:     %d\n", st.Authors)
		fmt.Printf("  categorie:  %d\n", st.Categories)
		fmt.Printf("  con testo:  %d\n", st.WithText)
		fmt.Printf("  copertine:  %d\n", stats.Covers)
	}
	if st.Articles != 4576 {
		fmt.Fprintf(os.Stderr, "attenzione: attesi 4576 articoli, trovati %d\n", st.Articles)
	}
	if len(stats.Missing) > 0 {
		fmt.Fprintf(os.Stderr, "attenzione: %d PDF non trovati sugli ISO\n", len(stats.Missing))
		for i, m := range stats.Missing {
			if i >= 10 {
				break
			}
			fmt.Fprintf(os.Stderr, "  %s\n", m)
		}
	}
	if !quiet {
		fmt.Printf("Copertine: %s\n", outCovers)
	}
	return nil
}

func extractFile(iso *media.ISO, name, dest string) error {
	r, _, err := iso.Open(name)
	if err != nil {
		return fmt.Errorf("%s non trovato nell'ISO: %w", name, err)
	}
	defer r.Close()
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func findAppDir(root string) (string, error) {
	candidates := []string{
		filepath.Join(root, "app"),
		filepath.Join(root, "app", "app"),
	}
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Join(c, "data", "LeScienze.db")); err == nil {
			return c, nil
		}
	}
	// Fallback: walk two levels looking for data/LeScienze.db.
	var found string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || found != "" {
			return nil
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), "LeScienze.db") &&
			strings.EqualFold(filepath.Base(filepath.Dir(p)), "data") {
			found = filepath.Dir(filepath.Dir(p))
		}
		return nil
	})
	if found != "" {
		return found, nil
	}
	return "", fmt.Errorf("estrazione riuscita ma data/LeScienze.db non trovato in %s", root)
}

func scanSizes(iso *media.ISO) map[string]int64 {
	out := map[string]int64{}
	for _, p := range iso.Paths() {
		low := strings.ToLower(strings.TrimPrefix(p, "/"))
		if !strings.HasPrefix(low, "articoli/") || !strings.HasSuffix(low, ".pdf") {
			continue
		}
		r, size, err := iso.Open(p)
		if err != nil {
			continue
		}
		r.Close()
		out[strings.ToLower(path.Base(p))] = size
	}
	return out
}
