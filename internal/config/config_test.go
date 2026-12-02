package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultsAreAbsolutized(t *testing.T) {
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !filepath.IsAbs(cfg.DBPath) {
		t.Errorf("DBPath non assoluto: %q", cfg.DBPath)
	}
	if cfg.Port != 8765 || cfg.Host != "127.0.0.1" {
		t.Errorf("default inattesi: %s:%d", cfg.Host, cfg.Port)
	}
	if cfg.PDFEnabled {
		t.Error("PDF abilitati senza --iso")
	}
}

func TestLoadPDFRequiresISO(t *testing.T) {
	cfg, err := Load([]string{"--pdf", "--iso", "/tmp/archivio.iso"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.PDFEnabled || cfg.ISOPath != "/tmp/archivio.iso" {
		t.Errorf("atteso PDF abilitati su ISO, ottenuto enabled=%v iso=%q", cfg.PDFEnabled, cfg.ISOPath)
	}

	cfg, err = Load([]string{"--pdf"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.PDFEnabled {
		t.Error("PDF abilitati senza ISO")
	}
}

func TestLoadAuthMustBePaired(t *testing.T) {
	if _, err := Load([]string{"--user", "famiglia"}); err == nil {
		t.Fatal("atteso errore con --user senza --pass")
	}
	if _, err := Load([]string{"--user", "famiglia", "--pass", "segreta"}); err != nil {
		t.Fatalf("coppia valida rifiutata: %v", err)
	}
}

func TestLoadRejectsUnknownArgs(t *testing.T) {
	if _, err := Load([]string{"--pippo"}); err == nil {
		t.Fatal("atteso errore su flag sconosciuto")
	}
	if _, err := Load([]string{"ciao"}); err == nil {
		t.Fatal("atteso errore su argomento posizionale")
	}
}

func TestLoadEnvironmentDefaults(t *testing.T) {
	t.Setenv("LESCIENZE_HOST", "0.0.0.0")
	t.Setenv("LESCIENZE_PORT", "9000")
	t.Setenv("LESCIENZE_DB", filepath.Join(t.TempDir(), "library.db"))
	t.Setenv("LESCIENZE_ISO", "/tmp/archivio.iso")
	t.Setenv("LESCIENZE_USER", "famiglia")
	t.Setenv("LESCIENZE_PASS", "segreta")

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Host != "0.0.0.0" || cfg.Port != 9000 {
		t.Errorf("indirizzo da ambiente ignorato: %s:%d", cfg.Host, cfg.Port)
	}
	if !cfg.PDFEnabled || cfg.ISOPath != "/tmp/archivio.iso" {
		t.Errorf("ISO da ambiente ignorata: enabled=%v iso=%q", cfg.PDFEnabled, cfg.ISOPath)
	}
	if cfg.User != "famiglia" || cfg.Pass != "segreta" {
		t.Errorf("credenziali da ambiente ignorate: %q/%q", cfg.User, cfg.Pass)
	}

	// Le opzioni esplicite devono avere la precedenza.
	cfg, err = Load([]string{"--host", "127.0.0.1", "--port", "8765", "--user", "altro", "--pass", "x"})
	if err != nil {
		t.Fatalf("Load con flag: %v", err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 8765 || cfg.User != "altro" {
		t.Errorf("i flag non hanno precedenza sull'ambiente: %+v", cfg)
	}
}

func TestLoadBadEnvironmentPortFallsBack(t *testing.T) {
	t.Setenv("LESCIENZE_PORT", "non-un-numero")
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 8765 {
		t.Errorf("porta di fallback attesa 8765, ottenuta %d", cfg.Port)
	}
}

func TestLoadRejectsNegativeRateLimit(t *testing.T) {
	if _, err := Load([]string{"--rate-limit", "-1"}); err == nil {
		t.Fatal("atteso errore con rate limit negativo")
	}
	if cfg, err := Load([]string{"--rate-limit", "5"}); err != nil || cfg.RateLimit != 5 {
		t.Fatalf("rate limit valido rifiutato: cfg=%+v err=%v", cfg, err)
	}
}

func TestFindCoversLayouts(t *testing.T) {
	root := t.TempDir()
	dbDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dbDir, "library.db")

	if got := FindCovers(db); got != "" {
		t.Fatalf("atteso nessun risultato, ottenuto %q", got)
	}

	// Layout dell'ISO: copertine/ accanto a data/.
	covers := filepath.Join(root, "copertine")
	if err := os.MkdirAll(covers, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindCovers(db); got != covers {
		t.Fatalf("atteso %q, ottenuto %q", covers, got)
	}
}

func TestLoadPDFDirectory(t *testing.T) {
	cfg, err := Load([]string{"--pdf-dir", "/tmp/pdf"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.PDFEnabled || cfg.MediaDir != "/tmp/pdf" {
		t.Errorf("atteso PDF abilitati da cartella, ottenuto enabled=%v dir=%q", cfg.PDFEnabled, cfg.MediaDir)
	}
	if cfg.ISOPath != "" {
		t.Errorf("ISO inattesa: %q", cfg.ISOPath)
	}

	cfg, err = Load([]string{"--pdf=false", "--pdf-dir", "/tmp/pdf"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.PDFEnabled {
		t.Error("--pdf=false deve disabilitare i PDF")
	}
}
