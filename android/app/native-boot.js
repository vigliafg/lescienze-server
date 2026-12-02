/* Le Scienze — avvio dell'app Android.
 *
 * Controlla se il database è già stato scaricato. Se manca mostra la
 * schermata di primo avvio, scarica il core dal server (con ripresa e
 * verifica SHA-256) e ricarica. Se c'è, collega l'interfaccia all'API
 * locale implementata in native-api.js.
 */
(function () {
  'use strict';

  window.__LESCIENZE_NATIVE__ = true;

  const STORE_KEY = 'lescienze.server';
  const plugin = () => {
    const c = window.Capacitor;
    return (c && c.Plugins && c.Plugins.ArchiveCore) || null;
  };

  function readConfig() {
    try { return JSON.parse(localStorage.getItem(STORE_KEY) || 'null'); }
    catch (_) { return null; }
  }

  function saveConfig(cfg) {
    localStorage.setItem(STORE_KEY, JSON.stringify(cfg));
  }

  async function waitPlugin() {
    for (let i = 0; i < 50; i++) {
      const p = plugin();
      if (p) return p;
      await new Promise(r => setTimeout(r, 100));
    }
    return null;
  }

  // PDF remoti: il plugin scarica il file dal server con Basic Auth, lo
  // mette nella cache dell'app e l'interfaccia lo legge dall'origine locale.
  function setupNativePDF(p) {
    p.clearPdfCache().catch(() => {});
    window.__nativePdfSource = async id => {
      const cfg = readConfig();
      if (!cfg || !cfg.url) {
        throw new Error('Server non configurato: torna al primo avvio e scarica l’archivio.');
      }
      let res;
      try {
        res = await p.fetchPdf({
          url: cfg.url + '/pdf/' + encodeURIComponent(String(id)),
          user: cfg.user || '',
          pass: cfg.pass || '',
          id: String(id),
        });
      } catch (e) {
        throw new Error('Server non raggiungibile. Il testo dell’articolo resta disponibile offline.');
      }
      try {
        const local = window.Capacitor.convertFileSrc(res.path);
        const r = await fetch(local);
        if (!r.ok) throw new Error('PDF non leggibile sul dispositivo.');
        const buf = await r.arrayBuffer();
        return { data: new Uint8Array(buf) };
      } finally {
        p.deletePdf({ path: res.path }).catch(() => {});
      }
    };
  }

  // Il tasto indietro di Android deve navigare nella cronologia dell'app,
  // non chiuderla dalla prima schermata.
  async function setupBackButton() {
    for (let i = 0; i < 50; i++) {
      const app = window.Capacitor && window.Capacitor.Plugins && window.Capacitor.Plugins.App;
      if (app && typeof app.addListener === 'function') {
        try {
          await app.addListener('backButton', ({ canGoBack }) => {
            if (canGoBack || (location.hash && location.hash !== '#/' && location.hash !== '')) {
              history.back();
            } else {
              app.exitApp();
            }
          });
          window.__backListener = true;
          return;
        } catch (_) { /* plugin non ancora pronto: riprovo */ }
      }
      await new Promise(r => setTimeout(r, 100));
    }
  }

  function normalizeBase(raw) {
    let s = (raw || '').trim().replace(/\/+$/, '');
    if (!s) throw new Error('Indica l’indirizzo del server.');
    if (!/^https?:\/\//i.test(s)) s = 'http://' + s;
    let u;
    try { u = new URL(s); } catch (_) { throw new Error('Indirizzo non valido.'); }
    if (!u.hostname) throw new Error('Indirizzo non valido.');
    return u.origin + (u.pathname === '/' ? '' : u.pathname.replace(/\/+$/, ''));
  }

  function bytes(n) {
    if (!Number.isFinite(n)) return '';
    const units = ['B', 'KB', 'MB', 'GB'];
    let i = 0;
    while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
    return n.toFixed(n >= 10 || i === 0 ? 0 : 1) + ' ' + units[i];
  }

  function el(id) { return document.getElementById(id); }

  function renderSetup() {
    const cfg = readConfig() || {};
    const suggested = cfg.url || 'http://lescienze.local:8765';
    document.body.innerHTML = `
      <div class="setup-wrap">
        <div class="setup-brand"><span>Le Scienze</span><em>Archivio 1968–2010</em></div>
        <div class="setup-card">
          <h1>Primo avvio</h1>
          <p>L’app funziona <b>offline</b>: per iniziare scarica una volta sola
            l’archivio (circa 256 MB) dal tuo server di casa.</p>
          <form id="setupForm" autocomplete="off">
            <label for="srvUrl">Indirizzo del server</label>
            <input id="srvUrl" type="url" inputmode="url" value="${suggested.replace(/"/g, '&quot;')}"
                   placeholder="http://192.168.1.10:8765" required>
            <details>
              <summary>Il server richiede una password?</summary>
              <label for="srvUser">Utente</label>
              <input id="srvUser" type="text" value="${(cfg.user || '').replace(/"/g, '&quot;')}">
              <label for="srvPass">Password</label>
              <input id="srvPass" type="password" value="${(cfg.pass || '').replace(/"/g, '&quot;')}">
            </details>
            <button id="setupStart" class="setup-btn" type="submit">Scarica archivio</button>
          </form>
          <div id="setupProgress" class="setup-progress" hidden>
            <div class="bar"><span id="setupBar"></span></div>
            <p id="setupStatus"></p>
          </div>
          <p id="setupError" class="setup-error" hidden></p>
          <p class="setup-hint">Il download può essere interrotto e ripreso.
            Se usi l’emulatore Android, l’indirizzo del computer è
            <code>http://10.0.2.2:8765</code>.</p>
        </div>
      </div>`;
    el('setupForm').addEventListener('submit', start);
  }

  async function start(event) {
    event.preventDefault();
    const p = plugin();
    const button = el('setupStart');
    const progress = el('setupProgress');
    const status = el('setupStatus');
    const bar = el('setupBar');
    const error = el('setupError');

    error.hidden = true;
    let base;
    try {
      base = normalizeBase(el('srvUrl').value);
    } catch (e) {
      error.textContent = e.message;
      error.hidden = false;
      return;
    }
    const user = el('srvUser').value.trim();
    const pass = el('srvPass').value;
    if ((user && !pass) || (!user && pass)) {
      error.textContent = 'Utente e password vanno indicati insieme.';
      error.hidden = false;
      return;
    }

    button.disabled = true;
    button.textContent = 'Connessione…';
    progress.hidden = false;
    bar.style.width = '2%';
    status.textContent = 'Contatto il server…';

    try {
      const res = await p.httpJson({ url: base + '/app/core.json', user, pass });
      if (!res || res.status !== 200) {
        throw new Error(res && res.status === 401
          ? 'Credenziali non valide.'
          : 'Il server ha risposto ' + (res ? res.status : 'sconosciuto') + '.');
      }
      const manifest = JSON.parse(res.body);
      if (!manifest || !manifest.sha256 || !manifest.url) {
        throw new Error('Risposta del server non valida.');
      }

      saveConfig({ url: base, user, pass });

      button.textContent = 'Download…';
      status.textContent = 'Scarico ' + bytes(manifest.size) + '…';
      await p.startDownload({
        url: base + manifest.url,
        sha256: manifest.sha256,
        size: manifest.size,
        user,
        pass,
      });

      let last = -1;
      for (;;) {
        await new Promise(r => setTimeout(r, 400));
        const st = await p.status();
        if (!st) continue;
        if (st.total > 0) {
          const pct = Math.min(99, Math.floor((st.received / st.total) * 100));
          if (pct !== last) {
            last = pct;
            bar.style.width = pct + '%';
            status.textContent = 'Scarico ' + bytes(st.received) + ' di ' + bytes(st.total) + ' · ' + pct + '%';
          }
        }
        if (st.state === 'done') {
          bar.style.width = '100%';
          status.textContent = 'Verifica completata. Apro l’archivio…';
          setTimeout(() => location.reload(), 700);
          return;
        }
        if (st.state === 'error') {
          throw new Error(st.error || 'Download non riuscito.');
        }
      }
    } catch (e) {
      progress.hidden = true;
      error.textContent = e.message || String(e);
      error.hidden = false;
      button.disabled = false;
      button.textContent = 'Riprova';
    }
  }

  window.__archiveGate = (async () => {
    const p = await waitPlugin();
    if (!p) return; // anteprima nel browser: comportamento web normale
    setupBackButton();
    try {
      const info = await p.dbInfo();
      if (info && info.exists && info.size > 0) {
        const cfg = readConfig();
        window.__nativeApi = window.NativeArchive.createNativeApi({
          batch: statements => p.sqlBatch({ statements }).then(r => r.results),
          pdfAvailable: !!(cfg && cfg.url),
        });
        setupNativePDF(p);
        // Scalda l'indice FTS5 in background: la prima ricerca manuale
        // altrimenti paga il caricamento delle pagine dell'indice.
        p.sqlBatch({
          statements: [{ sql: "SELECT rowid FROM search WHERE search MATCH 'a' LIMIT 1", params: [] }],
        }).catch(() => {});
        return;
      }
    } catch (e) {
      console.warn('Controllo database locale fallito:', e && e.message);
    }
    window.__archiveSetup = true;
    renderSetup();
  })();

  window.__archiveServerConfig = readConfig;
})();
