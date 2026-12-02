package enhance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lescienze/internal/llm"
)

// HistoryEntry is the lightweight record shown in the "altri articoli già
// tradotti" list. The enhanced article itself stays in enhance/<id>.json: the
// index only carries what is needed to list it, so the figures (stored as
// base64) are never duplicated.
type HistoryEntry struct {
	ArticleID   int64     `json:"article_id"`
	Title       string    `json:"title"`
	Year        int       `json:"year"`
	Number      int       `json:"number"`
	Month       string    `json:"month,omitempty"`
	Authors     string    `json:"authors,omitempty"`
	Created     time.Time `json:"created"`
	Model       string    `json:"model"`
	EditorModel string    `json:"editor_model,omitempty"`
	ImageModel  string    `json:"image_model,omitempty"`
	Options     Options   `json:"options"`
	CostUSD     float64   `json:"cost_usd,omitempty"`
	TotalTokens int       `json:"total_tokens,omitempty"`
	Figures     int       `json:"figures,omitempty"`
}

// historyFile is the on-disk shape of the index.
type historyFile struct {
	Version int            `json:"version"`
	Items   []HistoryEntry `json:"items"`
}

const historyVersion = 1

func (s *Service) historyPath() string {
	return filepath.Join(s.cfg.CacheDir, "enhance", "history.json")
}

// loadHistory reads the index, rebuilding it from the cached articles when it
// is missing or unreadable. It never fails New: a broken index only means an
// empty list until the next successful enhancement.
func (s *Service) loadHistory() {
	path := s.historyPath()
	if raw, err := os.ReadFile(path); err == nil {
		var f historyFile
		if json.Unmarshal(raw, &f) == nil && f.Version == historyVersion {
			s.history = s.filterHistory(f.Items)
			return
		}
		s.log.Warn("cronologia AI illeggibile, ricostruzione", "path", path)
	}
	items, err := s.rebuildHistory()
	if err != nil {
		s.log.Warn("cronologia AI non ricostruita", "err", err)
		return
	}
	s.history = items
	if err := s.writeHistory(items); err != nil {
		s.log.Warn("cronologia AI non salvata", "err", err)
	}
}

// rebuildHistory scans the cached enhanced articles. It is used on first start
// and whenever the index is missing, so results produced before this feature
// appear in the list too.
func (s *Service) rebuildHistory() ([]HistoryEntry, error) {
	dir := filepath.Join(s.cfg.CacheDir, "enhance")
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]HistoryEntry, len(list))
	for _, de := range list {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".json") || name == "history.json" {
			continue
		}
		rec, ok := readHistoryRecord(filepath.Join(dir, name))
		if !ok {
			continue
		}
		if prev, seen := byID[rec.ArticleID]; seen && prev.Created.After(rec.Created) {
			continue
		}
		byID[rec.ArticleID] = rec
	}
	items := make([]HistoryEntry, 0, len(byID))
	for _, it := range byID {
		items = append(items, it)
	}
	return s.filterHistory(items), nil
}

// historyRecord mirrors the subset of Enhanced needed by the index. Decoding
// into this struct skips paragraphs and base64 figures without keeping them
// in memory.
type historyRecord struct {
	ArticleID   int64     `json:"article_id"`
	Title       string    `json:"title"`
	Year        int       `json:"year"`
	Number      int       `json:"number"`
	Month       string    `json:"month"`
	Authors     string    `json:"authors"`
	Created     time.Time `json:"created"`
	Model       string    `json:"model"`
	EditorModel string    `json:"editor_model"`
	ImageModel  string    `json:"image_model"`
	Options     Options   `json:"options"`
	Usage       llm.Usage `json:"usage"`
	Figures     []struct {
		Kind string `json:"kind"`
	} `json:"figures"`
}

func readHistoryRecord(path string) (HistoryEntry, bool) {
	f, err := os.Open(path)
	if err != nil {
		return HistoryEntry{}, false
	}
	defer f.Close()
	var rec historyRecord
	if err := json.NewDecoder(f).Decode(&rec); err != nil {
		return HistoryEntry{}, false
	}
	if rec.ArticleID <= 0 || strings.TrimSpace(rec.Title) == "" {
		return HistoryEntry{}, false
	}
	return HistoryEntry{
		ArticleID:   rec.ArticleID,
		Title:       rec.Title,
		Year:        rec.Year,
		Number:      rec.Number,
		Month:       rec.Month,
		Authors:     rec.Authors,
		Created:     rec.Created,
		Model:       rec.Model,
		EditorModel: rec.EditorModel,
		ImageModel:  rec.ImageModel,
		Options:     rec.Options,
		CostUSD:     rec.Usage.CostUSD,
		TotalTokens: rec.Usage.TotalTokens,
		Figures:     len(rec.Figures),
	}, true
}

// recordHistory adds or refreshes one article in the index and persists it.
// Failures are logged only: a full disk must not invalidate a good result.
func (s *Service) recordHistory(e *Enhanced) {
	if e == nil {
		return
	}
	entry := HistoryEntry{
		ArticleID:   e.ArticleID,
		Title:       e.Title,
		Year:        e.Year,
		Number:      e.Number,
		Month:       e.Month,
		Authors:     e.Authors,
		Created:     e.Created,
		Model:       e.Model,
		EditorModel: e.EditorModel,
		ImageModel:  e.ImageModel,
		Options:     e.Options,
		CostUSD:     e.Usage.CostUSD,
		TotalTokens: e.Usage.TotalTokens,
		Figures:     len(e.Figures),
	}

	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	items := make([]HistoryEntry, 0, len(s.history)+1)
	replaced := false
	for _, it := range s.history {
		if it.ArticleID == entry.ArticleID {
			items = append(items, entry)
			replaced = true
			continue
		}
		items = append(items, it)
	}
	if !replaced {
		items = append(items, entry)
	}
	items = s.filterHistory(items)
	s.history = items
	if err := s.writeHistory(items); err != nil {
		s.log.Warn("cronologia AI non salvata", "article", entry.ArticleID, "err", err)
	}
}

// History returns the articles already enhanced on this edition, newest
// first. The slice is a copy: callers may keep it.
func (s *Service) History() []HistoryEntry {
	if s == nil {
		return nil
	}
	s.historyMu.RLock()
	defer s.historyMu.RUnlock()
	out := make([]HistoryEntry, len(s.history))
	copy(out, s.history)
	return out
}

// filterHistory drops entries that would not be readable on this edition (for
// example figures on a text-only server) and sorts newest first.
func (s *Service) filterHistory(items []HistoryEntry) []HistoryEntry {
	out := make([]HistoryEntry, 0, len(items))
	for _, it := range items {
		if it.ArticleID <= 0 || strings.TrimSpace(it.Title) == "" {
			continue
		}
		if !s.cfg.Images && it.Figures > 0 {
			continue
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Created.Equal(out[j].Created) {
			return out[i].ArticleID > out[j].ArticleID
		}
		return out[i].Created.After(out[j].Created)
	})
	return out
}

func (s *Service) writeHistory(items []HistoryEntry) error {
	raw, err := json.MarshalIndent(historyFile{Version: historyVersion, Items: items}, "", "  ")
	if err != nil {
		return err
	}
	path := s.historyPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
