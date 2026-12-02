// Package media gives access to the article PDFs independently of where they
// are stored: a single ISO image, a directory of files, or nowhere at all
// (text-only distribution).
package media

import (
	"errors"
	"io"
)

// Kind identifies the media backend in use.
type Kind string

const (
	KindNone      Kind = "none"
	KindISO       Kind = "iso"
	KindDirectory Kind = "directory"
)

// ErrUnavailable is returned when no media pack is configured.
var ErrUnavailable = errors.New("media non disponibili")

// Provider opens article PDFs by their archive file name.
type Provider interface {
	Kind() Kind
	// Open returns the PDF content and its size in bytes. The reader must be
	// closed by the caller and must support seeking so that HTTP Range
	// requests can be served without buffering the whole file.
	Open(name string) (io.ReadSeekCloser, int64, error)
	// Close releases the resources held by the provider.
	Close() error
}

// None is the text-only provider.
type None struct{}

// Kind implements Provider.
func (None) Kind() Kind { return KindNone }

// Open implements Provider.
func (None) Open(string) (io.ReadSeekCloser, int64, error) {
	return nil, 0, ErrUnavailable
}

// Close implements Provider.
func (None) Close() error { return nil }
