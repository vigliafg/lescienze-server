// Package httpx contains the HTTP middleware shared by the server: request
// logging, panic recovery and a response recorder that counts bytes/status.
package httpx

import (
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"
)

// Recorder wraps a ResponseWriter and remembers the status code and the
// number of bytes written.
type Recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
	wrote  bool
}

// WriteHeader records the status and forwards it once.
func (r *Recorder) WriteHeader(code int) {
	if r.wrote {
		return
	}
	r.status = code
	r.wrote = true
	r.ResponseWriter.WriteHeader(code)
}

// Write records the body length, defaulting the status to 200.
func (r *Recorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// ReadFrom keeps io.Copy fast paths working while counting bytes.
func (r *Recorder) ReadFrom(src io.Reader) (int64, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	n, err := io.Copy(r.ResponseWriter, src)
	r.bytes += n
	return n, err
}

// Flush forwards flushing when the underlying writer supports it.
func (r *Recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		if !r.wrote {
			r.WriteHeader(http.StatusOK)
		}
		f.Flush()
	}
}

// Unwrap gives http.ResponseController access to the original writer.
func (r *Recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Status returns the status code, defaulting to 200.
func (r *Recorder) Status() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

// Bytes returns the number of body bytes written.
func (r *Recorder) Bytes() int64 { return r.bytes }

// Logging records method, path, status, size and duration of each request.
// The query string is deliberately not logged: it may contain search terms.
func Logging(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &Recorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)

		status := rec.Status()
		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"bytes", rec.Bytes(),
			"duration_ms", float64(time.Since(start).Microseconds()) / 1000,
		}
		switch {
		case status >= http.StatusInternalServerError:
			log.Error("richiesta", attrs...)
		case status >= http.StatusBadRequest:
			log.Warn("richiesta", attrs...)
		default:
			log.Debug("richiesta", attrs...)
		}
	})
}

// Recovery turns a handler panic into a 500 JSON response and logs the stack,
// instead of dropping the connection without an answer.
func Recovery(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &Recorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				log.Error("panic durante la richiesta",
					"method", r.Method, "path", r.URL.Path,
					"panic", v, "stack", string(debug.Stack()))
				if !rec.wrote {
					rec.Header().Set("Content-Type", "application/json; charset=utf-8")
					rec.WriteHeader(http.StatusInternalServerError)
					_, _ = io.WriteString(rec, "{\"error\":\"errore interno\",\"status\":500}\n")
				}
			}
		}()
		next.ServeHTTP(rec, r)
	})
}
