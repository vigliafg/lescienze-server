#!/usr/bin/env python3
"""Verifica di accettazione di un server lescienze.

Esegue i controlli che contano davvero su un'installazione reale
(Raspberry Pi, mini PC, desktop) e stampa un esito leggibile.

    ./scripts/acceptance.py http://127.0.0.1:8765
    ./scripts/acceptance.py https://lescienze.local --auth famiglia:segreta
    ./scripts/acceptance.py http://127.0.0.1:8765 --full-core

Con --full-core scarica l'intero database e verifica lo SHA-256: è il
controllo più lento (256 MB) ma dimostra che il pacchetto media è
integro. Senza, controlla manifest e primo MB con Range.
"""

import argparse
import hashlib
import json
import ssl
import sys
import urllib.error
import urllib.request

EXPECTED = {
    "articles": 4576,
    "issues": 501,
    "with_text": 4574,
    "authors": 5269,
    "categories": 51,
    "first_year": 1968,
    "last_year": 2010,
}

SEARCHES = {
    "energia": 2367,
    "perche": 4151,
    "relativita": 300,
}

passed = 0
failed = 0


def report(ok, name, detail=""):
    global passed, failed
    if ok:
        passed += 1
        print(f"  ok   {name}" + (f"  ({detail})" if detail else ""))
    else:
        failed += 1
        print(f"  FAIL {name}" + (f"  ({detail})" if detail else ""))


def request(base, path, auth=None, headers=None, timeout=30):
    req = urllib.request.Request(base + path, headers=headers or {})
    if auth:
        import base64
        token = base64.b64encode(auth.encode()).decode()
        req.add_header("Authorization", "Basic " + token)
    ctx = ssl.create_default_context()
    if base.startswith("https://"):
        # Nome locale con CA interna: l'utente può esportare il certificato
        # e impostare SSL_CERT_FILE. Qui non disattiviamo la verifica.
        pass
    return urllib.request.urlopen(req, timeout=timeout, context=ctx)


def get_json(base, path, auth=None):
    with request(base, path, auth) as r:
        return json.loads(r.read().decode("utf-8"))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("base", nargs="?", default="http://127.0.0.1:8765")
    ap.add_argument("--auth", help="utente:password per Basic Auth")
    ap.add_argument("--full-core", action="store_true",
                    help="scarica tutto il database e verifica SHA-256")
    args = ap.parse_args()
    base = args.base.rstrip("/")

    print(f"Server: {base}")
    print()

    print("[1] salute e statistiche")
    try:
        h = get_json(base, "/api/health", args.auth)
        report(h.get("ok") is True, "health", f"versione {h.get('version')}")
    except Exception as e:
        report(False, "health", str(e))
        print("\nServer non raggiungibile: interrompo.")
        return 1

    try:
        s = get_json(base, "/api/stats", args.auth)
    except Exception as e:
        report(False, "stats", str(e))
        return 1

    for key, want in EXPECTED.items():
        got = s.get(key)
        report(got == want, f"stats.{key}", f"{got} (atteso {want})")
    report(bool(s.get("pdf_available")) in (True, False), "stats.pdf_available", str(s.get("pdf_available")))

    print()
    print("[2] indici")
    for path, key, want in (
        ("/api/volumes", None, 43),
        ("/api/authors", None, 5269),
        ("/api/categories", None, 51),
        ("/api/rubriche", None, 6),
    ):
        try:
            data = get_json(base, path, args.auth)
            report(len(data) == want, path, f"{len(data)} elementi (attesi {want})")
        except Exception as e:
            report(False, path, str(e))

    print()
    print("[3] ricerca full-text")
    for q, want in SEARCHES.items():
        try:
            r = get_json(base, f"/api/search?q={q}&per=1", args.auth)
            report(r.get("total") == want, f"ricerca «{q}»",
                   f"{r.get('total')} risultati, {r.get('took_ms')} ms")
        except Exception as e:
            report(False, f"ricerca «{q}»", str(e))

    try:
        r = get_json(base, "/api/search?q=&years=1990&per=1", args.auth)
        report(r.get("total") == 110, "filtro anno 1990", str(r.get("total")))
    except Exception as e:
        report(False, "filtro anno 1990", str(e))

    print()
    print("[4] lettura")
    try:
        a = get_json(base, "/api/article/1", args.auth)
        report(bool(a.get("title")), "articolo 1 titolo", a.get("title", "")[:48])
        report(bool(a.get("body_html")), "articolo 1 testo",
               f"{a.get('body_len')} caratteri")
        report(a.get("issue_total", 0) > 0, "articolo 1 numero",
               f"posizione {a.get('position')}/{a.get('issue_total')}")
    except Exception as e:
        report(False, "articolo 1", str(e))

    try:
        iss = get_json(base, "/api/issue/1", args.auth)
        report(len(iss.get("articles", [])) == 6, "numero 1", f"{len(iss.get('articles', []))} articoli")
    except Exception as e:
        report(False, "numero 1", str(e))

    print()
    print("[5] PDF e Range")
    if s.get("pdf_available"):
        try:
            with request(base, "/pdf/1", args.auth,
                         {"Range": "bytes=0-99"}) as r:
                body = r.read()
                report(r.status == 206 and len(body) == 100, "Range 0-99",
                       f"{r.status}, {len(body)} byte")
                cr = r.headers.get("Content-Range", "")
                report(cr.startswith("bytes 0-99/"), "Content-Range", cr)
        except Exception as e:
            report(False, "Range 0-99", str(e))

        try:
            request(base, "/pdf/999999", args.auth)
            report(False, "PDF inesistente", "atteso 404")
        except urllib.error.HTTPError as e:
            report(e.code == 404, "PDF inesistente", f"HTTP {e.code}")
        except Exception as e:
            report(False, "PDF inesistente", str(e))
    else:
        try:
            request(base, "/pdf/1", args.auth)
            report(False, "PDF disattivato", "atteso 404 in modalità solo testo")
        except urllib.error.HTTPError as e:
            report(e.code == 404, "PDF disattivato", f"HTTP {e.code}")
        except Exception as e:
            report(False, "PDF disattivato", str(e))

    print()
    print("[6] core per l'app Android")
    try:
        m = get_json(base, "/app/core.json", args.auth)
        report(bool(m.get("sha256")) and len(m["sha256"]) == 64,
               "manifest SHA-256", m.get("sha256", "")[:16] + "…")
        if args.full_core:
            h = hashlib.sha256()
            total = 0
            with request(base, "/app/core.db", args.auth, timeout=300) as r:
                while True:
                    chunk = r.read(1024 * 1024)
                    if not chunk:
                        break
                    total += len(chunk)
                    h.update(chunk)
            report(total == m.get("size") and h.hexdigest() == m.get("sha256"),
                   "database completo", f"{total} byte")
        else:
            with request(base, "/app/core.db", args.auth,
                         {"Range": "bytes=0-1048575"}, timeout=120) as r:
                part = r.read()
                report(r.status == 206 and len(part) == 1048576,
                       "primo MB", f"{len(part)} byte")
    except Exception as e:
        report(False, "core", str(e))

    print()
    print(f"{passed} controlli superati, {failed} falliti")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
