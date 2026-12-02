// Package config parses the command line and resolves the paths used by the
// archive: the SQLite database, the cover images and the optional media image.
package config

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config is the runtime configuration of the server.
type Config struct {
	Host        string
	Port        int
	DBPath      string
	CoversDir   string
	ISOPath     string
	MediaDir    string
	PDFEnabled  bool
	User        string
	Pass        string
	OpenBrowser bool
	Quiet       bool
	Debug       bool
	RateLimit   int
	Version     bool

	// HTTPS aggiuntivo (facoltativo): stessa applicazione, porta separata.
	TLSPort int
	TLSCert string
	TLSKey  string

	// Arricchimento LLM (OpenRouter o endpoint compatibile).
	LLMURL          string
	LLMKey          string // da --llm-key o ambiente: gestita dall'amministratore
	LLMKeyFile      string
	LLMModel        string // pulizia OCR e vision
	EditorModel     string // aggiornamento e note
	ImageModel      string
	ImagePrice      float64 // prezzo per figura quando il provider non lo espone
	LLMTimeout      int
	LLMWeb          bool
	EnhanceAuto     bool
	CacheDir        string
	PDFImages       string
	OriginalFigures bool
	EnhanceImages   bool
	LLMConcurrency  int
}

func newFlagSet(cfg *Config) *flag.FlagSet {
	fs := flag.NewFlagSet("lescienze", flag.ContinueOnError)
	fs.StringVar(&cfg.Host, "host", envOr("LESCIENZE_HOST", "127.0.0.1"), "indirizzo di ascolto")
	fs.IntVar(&cfg.Port, "port", envInt("LESCIENZE_PORT", 8765), "porta HTTP")
	fs.StringVar(&cfg.DBPath, "db", envOr("LESCIENZE_DB", "data/library.db"), "database SQLite dell'archivio")
	fs.StringVar(&cfg.CoversDir, "covers", envOr("LESCIENZE_COVERS", ""), "cartella delle copertine (default: dedotta dal database)")
	fs.StringVar(&cfg.ISOPath, "iso", envOr("LESCIENZE_ISO", ""), "immagine ISO con i PDF (vuoto = solo testo)")
	fs.StringVar(&cfg.MediaDir, "pdf-dir", envOr("LESCIENZE_PDF_DIR", ""), "cartella con i PDF, alternativa all'ISO")
	fs.BoolVar(&cfg.PDFEnabled, "pdf", true, "abilita la consultazione dei PDF")
	fs.StringVar(&cfg.User, "user", envOr("LESCIENZE_USER", ""), "utente per Basic Auth (vuoto = nessuna autenticazione)")
	fs.StringVar(&cfg.Pass, "pass", envOr("LESCIENZE_PASS", ""), "password per Basic Auth")
	fs.BoolVar(&cfg.OpenBrowser, "open", false, "apre il browser all'avvio")
	fs.BoolVar(&cfg.Quiet, "quiet", false, "riduce i log")
	fs.BoolVar(&cfg.Debug, "debug", false, "log dettagliato, richieste HTTP incluse")
	fs.IntVar(&cfg.RateLimit, "rate-limit", envInt("LESCIENZE_RATE_LIMIT", 0), "richieste al secondo per IP (0 = nessun limite)")
	fs.IntVar(&cfg.TLSPort, "tls-port", envInt("LESCIENZE_TLS_PORT", 0), "porta HTTPS aggiuntiva (0 = disattivata)")
	fs.StringVar(&cfg.TLSCert, "tls-cert", envOr("LESCIENZE_TLS_CERT", ""), "certificato TLS in formato PEM")
	fs.StringVar(&cfg.TLSKey, "tls-key", envOr("LESCIENZE_TLS_KEY", ""), "chiave privata TLS in formato PEM")
	fs.StringVar(&cfg.LLMURL, "llm-url", envOr("LESCIENZE_LLM_URL", "https://openrouter.ai/api/v1"), "endpoint LLM OpenAI-compatibile")
	fs.StringVar(&cfg.LLMKey, "llm-key", envOr("LESCIENZE_LLM_KEY", os.Getenv("OPENROUTER_API_KEY")), "chiave API del provider, gestita dall'amministratore (mai nei log)")
	fs.StringVar(&cfg.LLMKeyFile, "llm-key-file", envOr("LESCIENZE_LLM_KEY_FILE", "llm.key"), "file della chiave API, scrivibile dall'onboarding")
	fs.StringVar(&cfg.LLMModel, "llm-model", envOr("LESCIENZE_LLM_MODEL", "meta/muse-spark-1.3-contributor"), "modello veloce per pulizia OCR e vision")
	fs.StringVar(&cfg.EditorModel, "llm-editor-model", envOr("LESCIENZE_LLM_EDITOR_MODEL", "openai/gpt-oss-120b"), "modello editoriale per aggiornamento e note")
	fs.StringVar(&cfg.ImageModel, "image-model", envOr("LESCIENZE_IMAGE_MODEL", "black-forest-labs/flux-3-image-klein"), "modello immagini 1K")
	fs.Float64Var(&cfg.ImagePrice, "image-price", envFloat("LESCIENZE_IMAGE_PRICE", 0.008), "prezzo in USD per figura quando il provider non lo pubblica")
	fs.IntVar(&cfg.LLMTimeout, "llm-timeout", envInt("LESCIENZE_LLM_TIMEOUT", 180), "timeout per chiamata LLM in secondi")
	fs.BoolVar(&cfg.LLMWeb, "llm-web", envBool("LESCIENZE_LLM_WEB", true), "usa la ricerca web per l'aggiornamento scientifico")
	fs.BoolVar(&cfg.EnhanceAuto, "enhance-auto", envBool("LESCIENZE_ENHANCE_AUTO", false), "avvia la rilettura AI alla prima apertura (sconsigliato: è a pagamento)")
	fs.StringVar(&cfg.CacheDir, "cache-dir", envOr("LESCIENZE_CACHE_DIR", "cache"), "cartella per la cache dei testi migliorati")
	fs.StringVar(&cfg.PDFImages, "pdfimages", envOr("LESCIENZE_PDFIMAGES", "pdfimages"), "comando pdfimages per estrarre le figure dai PDF")
	fs.BoolVar(&cfg.OriginalFigures, "original-figures", envBool("LESCIENZE_ORIGINAL_FIGURES", true), "rigenera le figure originali del PDF quando possibile")
	fs.BoolVar(&cfg.EnhanceImages, "enhance-images", envBool("LESCIENZE_ENHANCE_IMAGES", true), "genera le figure per l'articolo arricchito")
	fs.IntVar(&cfg.LLMConcurrency, "llm-concurrency", envInt("LESCIENZE_LLM_CONCURRENCY", 8), "blocchi di testo elaborati in parallelo")
	fs.BoolVar(&cfg.Version, "version", false, "stampa la versione ed esce")
	return fs
}

// envOr returns the environment value for key, or def when it is unset or
// empty. Flags take precedence because they are parsed on top of these
// defaults; this lets a systemd EnvironmentFile keep the password out of the
// process list.
func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// envInt is envOr for integer values; a malformed value falls back to def and
// is reported later by the regular port validation.
func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "on", "yes":
		return true
	case "0", "false", "off", "no":
		return false
	}
	return def
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envFloat(key string, def float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return n
}

// Load parses args (without the program name) into a Config.
func Load(args []string) (*Config, error) {
	cfg := &Config{}
	fs := newFlagSet(cfg)
	fs.SetOutput(io.Discard)

	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if rest := fs.Args(); len(rest) > 0 {
		return nil, fmt.Errorf("argomenti non riconosciuti: %s", strings.Join(rest, " "))
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("porta non valida: %d", cfg.Port)
	}
	if cfg.RateLimit < 0 {
		return nil, fmt.Errorf("--rate-limit non può essere negativo")
	}
	if cfg.LLMTimeout < 10 {
		return nil, fmt.Errorf("--llm-timeout deve essere almeno 10 secondi")
	}
	if cfg.LLMConcurrency < 1 || cfg.LLMConcurrency > 8 {
		return nil, fmt.Errorf("--llm-concurrency deve essere tra 1 e 8")
	}
	if cfg.ImagePrice < 0 {
		return nil, fmt.Errorf("--image-price non può essere negativo")
	}
	if cfg.TLSPort < 0 || cfg.TLSPort > 65535 {
		return nil, fmt.Errorf("porta TLS non valida: %d", cfg.TLSPort)
	}
	if cfg.TLSPort == cfg.Port {
		return nil, fmt.Errorf("--tls-port deve essere diversa da --port")
	}
	if (cfg.TLSPort > 0) != (cfg.TLSCert != "" && cfg.TLSKey != "") {
		return nil, fmt.Errorf("--tls-port richiede --tls-cert e --tls-key")
	}
	if cfg.TLSCert != "" {
		cert, err := absPath(cfg.TLSCert)
		if err != nil {
			return nil, err
		}
		key, err := absPath(cfg.TLSKey)
		if err != nil {
			return nil, err
		}
		cfg.TLSCert, cfg.TLSKey = cert, key
	}
	if cfg.LLMKey == "" && cfg.LLMKeyFile != "" {
		p, err := expandHome(cfg.LLMKeyFile)
		if err != nil {
			return nil, err
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, fmt.Errorf("percorso della chiave non valido %q: %w", p, err)
		}
		cfg.LLMKeyFile = filepath.Clean(abs)
	}
	cache, err := absPath(cfg.CacheDir)
	if err != nil {
		return nil, err
	}
	cfg.CacheDir = cache
	if (cfg.User == "") != (cfg.Pass == "") {
		return nil, fmt.Errorf("--user e --pass vanno indicati insieme")
	}

	db, err := absPath(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	cfg.DBPath = db

	iso := ""
	if cfg.ISOPath != "" {
		iso, err = absPath(cfg.ISOPath)
		if err != nil {
			return nil, err
		}
	}
	cfg.ISOPath = iso

	mediaDir := ""
	if cfg.MediaDir != "" {
		mediaDir, err = absPath(cfg.MediaDir)
		if err != nil {
			return nil, err
		}
	}
	cfg.MediaDir = mediaDir
	cfg.PDFEnabled = cfg.PDFEnabled && (iso != "" || mediaDir != "")

	covers := ""
	if cfg.CoversDir != "" {
		covers, err = absPath(cfg.CoversDir)
		if err != nil {
			return nil, err
		}
	}
	cfg.CoversDir = covers
	if cfg.CoversDir == "" {
		cfg.CoversDir = FindCovers(db)
	}
	return cfg, nil
}

// Usage prints the command line reference.
func Usage(w io.Writer) {
	fs := newFlagSet(&Config{})
	fs.SetOutput(w)
	fmt.Fprintln(w, "Uso: lescienze [opzioni]")
	fmt.Fprintln(w)
	fs.PrintDefaults()
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Variabili d'ambiente (usate come default, le opzioni hanno la precedenza):")
	fmt.Fprintln(w, "  LESCIENZE_HOST, LESCIENZE_PORT, LESCIENZE_DB, LESCIENZE_COVERS,")
	fmt.Fprintln(w, "  LESCIENZE_ISO, LESCIENZE_PDF_DIR, LESCIENZE_USER, LESCIENZE_PASS,")
	fmt.Fprintln(w, "  LESCIENZE_RATE_LIMIT, LESCIENZE_CACHE_DIR,")
	fmt.Fprintln(w, "  LESCIENZE_TLS_PORT, LESCIENZE_TLS_CERT, LESCIENZE_TLS_KEY")
	fmt.Fprintln(w, "  LESCIENZE_LLM_URL, LESCIENZE_LLM_KEY, LESCIENZE_LLM_KEY_FILE,")
	fmt.Fprintln(w, "  LESCIENZE_LLM_MODEL, LESCIENZE_LLM_EDITOR_MODEL, LESCIENZE_IMAGE_MODEL,")
	fmt.Fprintln(w, "  LESCIENZE_IMAGE_PRICE,")
	fmt.Fprintln(w, "  LESCIENZE_LLM_TIMEOUT, LESCIENZE_LLM_WEB, LESCIENZE_ENHANCE_AUTO,")
	fmt.Fprintln(w, "  LESCIENZE_PDFIMAGES, LESCIENZE_ORIGINAL_FIGURES, LESCIENZE_ENHANCE_IMAGES,")
	fmt.Fprintln(w, "  LESCIENZE_LLM_CONCURRENCY")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Utili per systemd: la password resta nel file di ambiente e non")
	fmt.Fprintln(w, "compare nella lista dei processi.")
}

// FindCovers looks for the cover directory next to the database, accepting
// the layouts used by the ISO ("copertine/") and by the clone ("web/covers/").
func FindCovers(dbPath string) string {
	dir := filepath.Dir(dbPath)
	candidates := []string{
		filepath.Join(dir, "..", "copertine"),
		filepath.Join(dir, "copertine"),
		filepath.Join(dir, "..", "covers"),
		filepath.Join(dir, "covers"),
		filepath.Join(dir, "..", "web", "covers"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return filepath.Clean(abs)
			}
		}
	}
	return ""
}

// expandHome resolves a leading ~ to the user's home directory.
func expandHome(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	return p, nil
}

func absPath(p string) (string, error) {
	p = os.ExpandEnv(strings.TrimSpace(p))
	if p == "" {
		return "", nil
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("percorso non valido %q: %w", p, err)
	}
	return filepath.Clean(abs), nil
}
