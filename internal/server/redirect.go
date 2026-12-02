package server

import (
	"net"
	"net/http"
	"strconv"
	"strings"
)

// httpBypassCookie keeps a device on HTTP when it cannot (or does not want
// to) trust the local TLS certificate.
const httpBypassCookie = "ls-http"

// RedirectToTLS sends browser navigations from the HTTP port to the HTTPS
// port. API calls, PDF range requests and other subresources are not touched,
// so the Android app and scripts keep working on plain HTTP.
//
// Query parameters: ?http=1 keeps the session on HTTP (cookie), ?https=1
// removes the preference and redirects to HTTPS.
func RedirectToTLS(next http.Handler, tlsPort int) http.Handler {
	if tlsPort <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("https") == "1" {
			http.SetCookie(w, &http.Cookie{
				Name: httpBypassCookie, Value: "", Path: "/", MaxAge: -1,
				SameSite: http.SameSiteLaxMode,
			})
			redirectTLS(w, r, tlsPort, true)
			return
		}
		if q.Get("http") == "1" {
			http.SetCookie(w, &http.Cookie{
				Name: httpBypassCookie, Value: "1", Path: "/",
				MaxAge: 365 * 24 * 60 * 60, SameSite: http.SameSiteLaxMode,
			})
			u := *r.URL
			q.Del("http")
			u.RawQuery = q.Encode()
			http.Redirect(w, r, u.String(), http.StatusFound)
			return
		}
		if c, err := r.Cookie(httpBypassCookie); err == nil && c.Value == "1" {
			next.ServeHTTP(w, r)
			return
		}
		if isNavigation(r) {
			redirectTLS(w, r, tlsPort, false)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if r.Header.Get("Sec-Fetch-Mode") == "navigate" {
		return true
	}
	// Client più vecchi senza Sec-Fetch-Mode.
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func redirectTLS(w http.ResponseWriter, r *http.Request, tlsPort int, stripHTTPS bool) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	port := ""
	if tlsPort != 443 {
		port = ":" + strconv.Itoa(tlsPort)
	}
	u := *r.URL
	if stripHTTPS {
		q := u.Query()
		q.Del("https")
		u.RawQuery = q.Encode()
	}
	http.Redirect(w, r, "https://"+host+port+u.RequestURI(), http.StatusTemporaryRedirect)
}

// HSTS adds the Strict-Transport-Security header to the HTTPS responses.
func HSTS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}
