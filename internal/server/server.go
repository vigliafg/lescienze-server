// Package server runs the HTTP server with graceful shutdown.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Options configures the HTTP server.
type Options struct {
	Handler           http.Handler
	Log               *slog.Logger
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
	// TLSConfig enables HTTPS on the listener; certificates must be loaded
	// into it. When nil the listener speaks plain HTTP.
	TLSConfig *tls.Config
}

func (o *Options) defaults() {
	if o.ReadHeaderTimeout <= 0 {
		o.ReadHeaderTimeout = 10 * time.Second
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 2 * time.Minute
	}
	if o.ShutdownTimeout <= 0 {
		o.ShutdownTimeout = 5 * time.Second
	}
}

// Serve accepts connections on ln until ctx is cancelled, then stops
// accepting and waits for in-flight requests up to ShutdownTimeout. It
// returns nil on a clean shutdown.
func Serve(ctx context.Context, ln net.Listener, opt Options) error {
	if opt.Handler == nil {
		return errors.New("handler mancante")
	}
	opt.defaults()

	srv := &http.Server{
		Handler:           opt.Handler,
		ReadHeaderTimeout: opt.ReadHeaderTimeout,
		IdleTimeout:       opt.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		if opt.TLSConfig != nil {
			srv.TLSConfig = opt.TLSConfig
			errCh <- srv.ServeTLS(ln, "", "")
			return
		}
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		if opt.Log != nil {
			opt.Log.Info("arresto in corso")
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), opt.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Close the remaining connections so the process can exit.
		_ = srv.Close()
		return err
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
