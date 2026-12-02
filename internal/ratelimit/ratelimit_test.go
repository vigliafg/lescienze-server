package ratelimit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllowBurstThenRefill(t *testing.T) {
	l := New(2) // burst 5
	base := time.Unix(1700000000, 0)
	l.now = func() time.Time { return base }

	for i := 0; i < 5; i++ {
		if !l.Allow("1.2.3.4") {
			t.Fatalf("richiesta %d rifiutata dentro il burst", i+1)
		}
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("sesta richiesta accettata oltre il burst")
	}

	base = base.Add(500 * time.Millisecond) // 2 req/s → 1 token
	if !l.Allow("1.2.3.4") {
		t.Fatal("token non ricaricato dopo 500 ms")
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("secondo token disponibile senza tempo")
	}
}

func TestClientsAreIndependent(t *testing.T) {
	l := New(1)
	base := time.Unix(1700000000, 0)
	l.now = func() time.Time { return base }

	for i := 0; i < 5; i++ { // burst minimo
		if !l.Allow("a") {
			t.Fatal("client a bloccato troppo presto")
		}
	}
	if l.Allow("a") {
		t.Fatal("client a non bloccato")
	}
	if !l.Allow("b") {
		t.Fatal("client b bloccato dal client a")
	}
}

func TestNilLimiterAllows(t *testing.T) {
	var l *Limiter
	if !l.Allow("x") {
		t.Fatal("limiter nil deve consentire")
	}
	h := Limit(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("atteso 204, ottenuto %d", rec.Code)
	}
}

func TestMiddlewareReturns429(t *testing.T) {
	l := New(1)
	l.now = func() time.Time { return time.Unix(1700000000, 0) }
	h := Limit(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 5; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
		req.RemoteAddr = "192.0.2.10:5555"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("richiesta %d: atteso 200, ottenuto %d", i+1, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	req.RemoteAddr = "192.0.2.10:5555"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("atteso 429, ottenuto %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") != "1" {
		t.Errorf("Retry-After mancante")
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON non valido: %v", err)
	}
	if body["status"] != float64(429) {
		t.Errorf("status inatteso: %v", body["status"])
	}
}

func TestSweepDropsIdleClients(t *testing.T) {
	l := New(1)
	base := time.Unix(1700000000, 0)
	l.now = func() time.Time { return base }
	l.Allow("old")
	base = base.Add(11 * time.Minute)
	l.Allow("new")
	if _, ok := l.bucket["old"]; ok {
		t.Error("client inattivo non rimosso")
	}
}
