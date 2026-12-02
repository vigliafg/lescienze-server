package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// startServer launches Serve on a random loopback port and returns the base
// URL plus the channel carrying its result.
func startServer(ctx context.Context, t *testing.T, h http.Handler, opt Options) (string, <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	done := make(chan error, 1)
	opt.Handler = h
	go func() { done <- Serve(ctx, ln, opt) }()

	// Wait until the listener answers before returning.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(base + "/ping")
		if err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return base, done
}

func waitResult(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("Serve non è terminato entro 3 secondi")
		return nil
	}
}

func TestGracefulShutdownWaitsForInflightRequest(t *testing.T) {
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			time.Sleep(150 * time.Millisecond)
			_, _ = io.WriteString(w, "fatto")
			return
		}
		_, _ = io.WriteString(w, "ok")
	})

	ctx, cancel := context.WithCancel(context.Background())
	base, done := startServer(ctx, t, h, Options{ShutdownTimeout: 2 * time.Second})

	type result struct {
		body string
		err  error
	}
	res := make(chan result, 1)
	go func() {
		resp, err := http.Get(base + "/slow")
		if err != nil {
			res <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		res <- result{body: string(b), err: err}
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("la richiesta lenta non è mai arrivata al server")
	}
	cancel()

	r := <-res
	if r.err != nil || r.body != "fatto" {
		t.Errorf("richiesta in corso interrotta: body=%q err=%v", r.body, r.err)
	}
	if err := waitResult(t, done); err != nil {
		t.Errorf("arresto non pulito: %v", err)
	}
}

func TestShutdownTimeoutIsEnforced(t *testing.T) {
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			time.Sleep(300 * time.Millisecond)
			_, _ = io.WriteString(w, "lento")
			return
		}
		_, _ = io.WriteString(w, "ok")
	})

	ctx, cancel := context.WithCancel(context.Background())
	base, done := startServer(ctx, t, h, Options{ShutdownTimeout: 30 * time.Millisecond})

	go func() {
		resp, err := http.Get(base + "/slow")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("la richiesta lenta non è mai arrivata al server")
	}
	cancel()

	err := waitResult(t, done)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("atteso DeadlineExceeded, ottenuto %v", err)
	}
}

func TestServeReturnsOnClosedListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	err = Serve(context.Background(), ln, Options{
		Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	})
	if err == nil {
		t.Error("atteso errore su listener chiuso")
	}
}

func TestServeWithCanceledContext(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, ln, Options{
			Handler:         http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
			ShutdownTimeout: time.Second,
		})
	}()
	if err := waitResult(t, done); err != nil {
		t.Errorf("atteso arresto pulito, ottenuto %v", err)
	}
}
