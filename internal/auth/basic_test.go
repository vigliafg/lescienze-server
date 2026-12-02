package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBasicDisabledWhenEmpty(t *testing.T) {
	h := Basic("", "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("atteso 204 senza auth, ottenuto %d", rec.Code)
	}
}

func TestBasicRequiresCredentials(t *testing.T) {
	h := Basic("famiglia", "segreta", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("atteso 401, ottenuto %d", rec.Code)
	}
	challenge := rec.Header().Get("WWW-Authenticate")
	if challenge == "" {
		t.Error("header WWW-Authenticate mancante")
	}
	if !strings.Contains(challenge, "Le Scienze") || !strings.Contains(challenge, "charset") {
		t.Errorf("challenge inattesa: %q", challenge)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("famiglia", "sbagliata")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("atteso 401 con password errata, ottenuto %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("famiglia", "segreta")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("atteso 204 con credenziali valide, ottenuto %d", rec.Code)
	}
}
