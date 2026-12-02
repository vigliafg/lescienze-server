package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func handlerOK() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
}

func TestRedirectNavigation(t *testing.T) {
	h := RedirectToTLS(handlerOK(), 4559)
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:4557/articolo/1?q=x", nil)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("atteso 307, ottenuto %d", rec.Code)
	}
	want := "https://192.168.1.10:4559/articolo/1?q=x"
	if got := rec.Header().Get("Location"); got != want {
		t.Fatalf("location %q, attesa %q", got, want)
	}
}

func TestRedirectSkipsAPI(t *testing.T) {
	h := RedirectToTLS(handlerOK(), 4559)
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:4557/api/stats", nil)
	req.Header.Set("Sec-Fetch-Mode", "cors")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("API reindirizzata: %d %q", rec.Code, rec.Body.String())
	}
}

func TestRedirectAcceptHTML(t *testing.T) {
	h := RedirectToTLS(handlerOK(), 4559)
	req := httptest.NewRequest(http.MethodGet, "http://nipogi-casa:4557/", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("atteso 307, ottenuto %d", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "https://nipogi-casa:4559/" {
		t.Fatalf("location inattesa: %q", got)
	}
}

func TestRedirectPort443(t *testing.T) {
	h := RedirectToTLS(handlerOK(), 443)
	req := httptest.NewRequest(http.MethodGet, "http://nipogi-casa:4557/x", nil)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Location"); got != "https://nipogi-casa/x" {
		t.Fatalf("location inattesa: %q", got)
	}
}

func TestHTTPBypass(t *testing.T) {
	h := RedirectToTLS(handlerOK(), 4559)

	// ?http=1 imposta il cookie e resta su HTTP.
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:4557/articolo/1?http=1", nil)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("atteso 302, ottenuto %d", rec.Code)
	}
	if got := rec.Header().Get("Location"); !strings.HasSuffix(got, "/articolo/1") {
		t.Fatalf("location inattesa: %q", got)
	}
	var cookie string
	for _, c := range rec.Result().Cookies() {
		if c.Name == httpBypassCookie && c.Value == "1" {
			cookie = c.String()
		}
	}
	if cookie == "" {
		t.Fatal("cookie di bypass mancante")
	}

	// Con il cookie la pagina resta su HTTP.
	req = httptest.NewRequest(http.MethodGet, "http://192.168.1.10:4557/articolo/1", nil)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.AddCookie(&http.Cookie{Name: httpBypassCookie, Value: "1"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200 con bypass, ottenuto %d", rec.Code)
	}

	// ?https=1 rimuove il cookie e riporta a HTTPS.
	req = httptest.NewRequest(http.MethodGet, "http://192.168.1.10:4557/articolo/1?https=1", nil)
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.AddCookie(&http.Cookie{Name: httpBypassCookie, Value: "1"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("atteso 307, ottenuto %d", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "https://192.168.1.10:4559/articolo/1" {
		t.Fatalf("location inattesa: %q", got)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == httpBypassCookie && c.MaxAge < 0 {
			return
		}
	}
	t.Fatal("cookie di bypass non cancellato")
}

func TestTLSConfigInOptions(t *testing.T) {
	// Compile-time check: Options has the TLS field used by main.
	_ = Options{TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
}

func TestHSTS(t *testing.T) {
	rec := httptest.NewRecorder()
	HSTS(handlerOK()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "https://x/", nil))
	if h := rec.Header().Get("Strict-Transport-Security"); !strings.Contains(h, "max-age=") {
		t.Fatalf("HSTS mancante: %q", h)
	}
}
