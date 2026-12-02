# PDF.js

Vendored copy of **PDF.js 4.10.38**, legacy build, used by the in-page
article viewer (`mountPDF` in `app.js`).

- `pdf.min.mjs` — <https://unpkg.com/pdfjs-dist@4.10.38/legacy/build/pdf.min.mjs>
- `pdf.worker.min.mjs` — <https://unpkg.com/pdfjs-dist@4.10.38/legacy/build/pdf.worker.min.mjs>
- `LICENSE` — Apache License 2.0, from the same package.

The legacy build is used so the viewer also works on slightly older mobile
browsers. Both files are embedded in the Go binary and served from `/pdfjs/`.
The server forces `Content-Type: text/javascript` for `.mjs` because
`X-Content-Type-Options: nosniff` is enabled.

To update, replace both files with the same version from `pdfjs-dist` and keep
the worker and the main library in sync.
