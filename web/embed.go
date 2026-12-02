// Package web contains the static user interface served by the backend.
//
// The UI is plain HTML/CSS/JavaScript with no build step, so it can be
// embedded in the Go binary for desktop and server use, and copied as-is
// into the Capacitor wrapper for Android.
package web

import "embed"

// FS holds the frontend assets.
//
//go:embed index.html app.js style.css sw.js manifest.webmanifest icons pdfjs
var FS embed.FS
