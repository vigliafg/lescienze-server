package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"lescienze/internal/aikey"
	"lescienze/internal/enhance"
)

const maxKeyBody = 16 << 10

type keyCheck struct {
	Usage     float64  `json:"usage"`
	Limit     *float64 `json:"limit,omitempty"`
	Remaining *float64 `json:"remaining,omitempty"`
	FreeTier  bool     `json:"is_free_tier,omitempty"`
}

type aiStatus struct {
	Key         aikey.Status
	TextModel   string
	EditorModel string
	ImageModel  string
	Images      bool
	Web         bool
	Configured  bool // models are ready, even without a key
	Ready       bool // key present and usable
	DocsURL     string
}

func (s *Server) aiStatus() aiStatus {
	st := aiStatus{DocsURL: "https://openrouter.ai/keys"}
	if s.keys != nil {
		st.Key = s.keys.Status()
	}
	st.TextModel = s.cfg.LLMModel
	st.EditorModel = s.cfg.EditorModel
	st.ImageModel = s.cfg.ImageModel
	st.Web = s.cfg.LLMWeb
	if s.enhancer != nil {
		st.Configured = s.enhancer.Configured()
		st.Ready = s.enhancer.Enabled()
		st.Images = s.enhancer.Images()
	}
	return st
}

// handleAIStatus describes the key and the models configured on the server.
func (s *Server) handleAIStatus(w http.ResponseWriter, r *http.Request) {
	st := s.aiStatus()
	resp := s.aiStatusJSON(st)
	if r.URL.Query().Get("verify") == "1" && st.Ready && isOpenRouter(s.cfg.LLMURL) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		if check, err := s.verifyKey(ctx, s.keys.Get()); err == nil {
			resp["credits"] = check
		} else {
			resp["credits_error"] = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) aiStatusJSON(st aiStatus) map[string]any {
	return map[string]any{
		"configured":    st.Key.Configured,
		"ai_configured": st.Configured,
		"ai_ready":      st.Ready,
		"source":        st.Key.Source,
		"masked":        st.Key.Masked,
		"path":          st.Key.Path,
		"editable":      st.Key.Editable,
		"text_model":    st.TextModel,
		"editor_model":  st.EditorModel,
		"image_model":   st.ImageModel,
		"images":        st.Images,
		"web":           st.Web,
		"docs_url":      st.DocsURL,
	}
}

// handleAIHistory lists the articles already enhanced on this edition. It only
// reads the local index: no provider call is made and no key is needed.
func (s *Server) handleAIHistory(w http.ResponseWriter, r *http.Request) {
	items := []enhance.HistoryEntry{}
	if s.enhancer != nil {
		items = s.enhancer.History()
	}
	total := len(items)
	limit := intParam(r.URL.Query().Get("limit"), 30)
	if limit <= 0 {
		limit = 30
	}
	if limit > 200 {
		limit = 200
	}
	offset := intParam(r.URL.Query().Get("offset"), 0)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items[offset:end],
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// handleAISetKey validates and stores the key, then enables the AI features
// without restarting the server.
func (s *Server) handleAISetKey(w http.ResponseWriter, r *http.Request) {
	if s.keys == nil {
		writeError(w, http.StatusServiceUnavailable, "archivio chiave non configurato")
		return
	}
	if s.cfg.LLMModel == "" {
		writeError(w, http.StatusServiceUnavailable, "nessun modello di testo configurato")
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxKeyBody))
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "richiesta non valida")
		return
	}
	key := aikey.Normalize(body.Key)
	if err := aikey.Validate(key); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if isOpenRouter(s.cfg.LLMURL) && !strings.HasPrefix(key, "sk-or-") {
		writeError(w, http.StatusBadRequest, "una chiave OpenRouter inizia con sk-or-")
		return
	}

	resp := map[string]any{"ok": true, "verified": false}
	var warn string
	if isOpenRouter(s.cfg.LLMURL) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		check, err := s.verifyKey(ctx, key)
		cancel()
		switch {
		case err == nil:
			resp["verified"] = true
			resp["credits"] = check
		case isAuthError(err):
			writeError(w, http.StatusBadRequest, "chiave rifiutata da OpenRouter: controllala e riprova")
			return
		default:
			// Rete assente o provider irraggiungibile: salvo comunque e lo dico.
			warn = "chiave salvata ma non verificata: " + err.Error()
		}
	}

	if err := s.keys.Set(key); err != nil {
		if errors.Is(err, aikey.ErrManagedByEnv) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if warn != "" {
		resp["warning"] = warn
	}
	resp["status"] = s.aiStatusJSON(s.aiStatus())
	writeJSON(w, http.StatusOK, resp)
}

// handleAIDeleteKey removes the key file.
func (s *Server) handleAIDeleteKey(w http.ResponseWriter, r *http.Request) {
	if s.keys == nil {
		writeError(w, http.StatusServiceUnavailable, "archivio chiave non configurato")
		return
	}
	if err := s.keys.Clear(); err != nil {
		if errors.Is(err, aikey.ErrManagedByEnv) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": s.aiStatusJSON(s.aiStatus())})
}

func isOpenRouter(url string) bool {
	return strings.Contains(strings.ToLower(url), "openrouter.ai")
}

type authError struct{ msg string }

func (e authError) Error() string { return e.msg }

func isAuthError(err error) bool {
	var ae authError
	return errors.As(err, &ae)
}

// verifyKey calls GET /key on the provider (OpenRouter) and returns the label
// and credit information.
func (s *Server) verifyKey(ctx context.Context, key string) (keyCheck, error) {
	if strings.TrimSpace(key) == "" {
		return keyCheck{}, authError{"nessuna chiave configurata"}
	}
	endpoint := strings.TrimRight(s.cfg.LLMURL, "/") + "/key"
	if s.verifyURL != "" {
		endpoint = strings.TrimRight(s.verifyURL, "/") + "/key"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return keyCheck{}, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return keyCheck{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return keyCheck{}, authError{fmt.Sprintf("provider HTTP %d", resp.StatusCode)}
	}
	if resp.StatusCode != http.StatusOK {
		return keyCheck{}, fmt.Errorf("provider HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Data keyCheck `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return keyCheck{}, fmt.Errorf("risposta del provider non valida: %w", err)
	}
	check := payload.Data
	if check.Limit != nil {
		rem := *check.Limit - check.Usage
		check.Remaining = &rem
	}
	return check, nil
}
