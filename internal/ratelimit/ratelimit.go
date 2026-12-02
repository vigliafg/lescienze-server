// Package ratelimit implements the optional per-client request limit used
// when the server is reachable from a network.
package ratelimit

import (
	"net"
	"net/http"
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter is a per-client token bucket. A nil *Limiter allows everything, so
// callers can keep it disabled without conditionals.
type Limiter struct {
	rate   float64
	burst  float64
	mu     sync.Mutex
	now    func() time.Time
	last   time.Time
	bucket map[string]*bucket
}

// New builds a limiter that accepts perSecond requests per client, with a
// short burst for page loads. A non-positive value disables the limit.
func New(perSecond int) *Limiter {
	if perSecond <= 0 {
		return nil
	}
	rate := float64(perSecond)
	burst := rate * 2
	if burst < 5 {
		burst = 5
	}
	return &Limiter{
		rate:   rate,
		burst:  burst,
		now:    time.Now,
		bucket: make(map[string]*bucket),
	}
}

// Allow consumes one token for key and reports whether the request may pass.
func (l *Limiter) Allow(key string) bool {
	if l == nil {
		return true
	}
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.last) > time.Minute {
		l.sweep(now)
		l.last = now
	}

	b := l.bucket[key]
	if b == nil {
		b = &bucket{tokens: l.burst, last: now}
		l.bucket[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.rate
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *Limiter) sweep(now time.Time) {
	for key, b := range l.bucket {
		if now.Sub(b.last) > 10*time.Minute {
			delete(l.bucket, key)
		}
	}
}

// Limit wraps next with the limiter. It is a no-op when l is nil.
func Limit(l *Limiter, next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Allow(clientIP(r)) {
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"troppe richieste","status":429}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP uses RemoteAddr only: X-Forwarded-For is client controlled and is
// not trusted unless a reverse proxy is explicitly configured.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
