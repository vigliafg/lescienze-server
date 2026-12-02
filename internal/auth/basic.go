// Package auth implements the optional HTTP Basic authentication used by the
// self-hosted server.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
)

// Basic protects next with HTTP Basic authentication.
//
// When user and pass are both empty the middleware is a no-op, which is the
// expected mode for the desktop build listening on localhost only.
func Basic(user, pass string, next http.Handler) http.Handler {
	if user == "" && pass == "" {
		return next
	}

	wantUser := sha256.Sum256([]byte(user))
	wantPass := sha256.Sum256([]byte(pass))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if ok {
			gotUser := sha256.Sum256([]byte(u))
			gotPass := sha256.Sum256([]byte(p))
			userOK := subtle.ConstantTimeCompare(gotUser[:], wantUser[:]) == 1
			passOK := subtle.ConstantTimeCompare(gotPass[:], wantPass[:]) == 1
			if userOK && passOK {
				next.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Le Scienze", charset="UTF-8"`)
		http.Error(w, "autenticazione richiesta", http.StatusUnauthorized)
	})
}
