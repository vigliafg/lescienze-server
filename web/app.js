/* ==========================================================================
   Le Scienze — archivio 1968–2010
   ========================================================================== */
'use strict';

const app = document.getElementById('app');
const cache = { stats: null, volumes: null, authors: null, categories: null, rubriche: null };

/* ---------- utilities ---------------------------------------------------- */
const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

function esc(s) {
  return String(s == null ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}
function cap(s) { return s ? s.charAt(0).toUpperCase() + s.slice(1) : s; }
function num(n) { return new Intl.NumberFormat('it-IT').format(n); }
function debounce(fn, ms = 220) {
  let t; return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}
function normalize(s) {
  return (s || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
}
function truncate(s, n) {
  if (!s || s.length <= n) return s || '';
  const cut = s.slice(0, n);
  const i = cut.lastIndexOf(' ');
  return cut.slice(0, i > n * 0.6 ? i : n).trimEnd() + '…';
}
function fmtIssue(a) {
  return `${cap(a.month)} ${a.year} · N° ${a.number}`;
}
function fmtSize(bytes) {
  if (!bytes) return '—';
  return (bytes / 1048576).toFixed(1).replace('.', ',') + ' MB';
}

async function jget(path) {
  // Nell'app Android i dati arrivano dal database locale, non dal server.
  if (window.__nativeApi) return window.__nativeApi.handle(path);
  let r;
  try {
    r = await fetch(path, { headers: { Accept: 'application/json' } });
  } catch (_) {
    throw new Error(document.documentElement.classList.contains('ios')
      ? "Sei offline. Su iPhone e iPad l'archivio richiede la connessione al server: riconnettiti e riprova."
      : 'Server non raggiungibile. Controlla la connessione e riprova.');
  }
  if (!r.ok) {
    let msg = 'Errore ' + r.status;
    try { const e = await r.json(); msg = e.error || msg; } catch (_) {}
    throw new Error(msg);
  }
  return r.json();
}
async function jpost(path, body) {
  let r;
  try {
    r = await fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(body || {}),
    });
  } catch (_) {
    throw new Error('Server non raggiungibile. Controlla la connessione e riprova.');
  }
  let data = null;
  try { data = await r.json(); } catch (_) {}
  if (!r.ok) throw new Error((data && data.error) || 'Errore ' + r.status);
  return data || {};
}

async function jdel(path) {
  let r;
  try {
    r = await fetch(path, { method: 'DELETE', headers: { Accept: 'application/json' } });
  } catch (_) {
    throw new Error('Server non raggiungibile. Controlla la connessione e riprova.');
  }
  let data = null;
  try { data = await r.json(); } catch (_) {}
  if (!r.ok) throw new Error((data && data.error) || 'Errore ' + r.status);
  return data || {};
}

function getStats() { return cache.stats ||= jget('/api/stats'); }
function getVolumes() { return cache.volumes ||= jget('/api/volumes'); }
function getAuthors() { return cache.authors ||= jget('/api/authors'); }
function getCategories() { return cache.categories ||= jget('/api/categories'); }
function getRubriche() { return cache.rubriche ||= jget('/api/rubriche'); }

function toast(msg) {
  const t = document.getElementById('toast');
  t.textContent = msg;
  t.classList.add('on');
  clearTimeout(t._h);
  t._h = setTimeout(() => t.classList.remove('on'), 2400);
}

function loading(label = 'Caricamento…') {
  return `<div class="loading"><div class="spinner"></div>${esc(label)}</div>`;
}
function errorBox(err) {
  return `<div class="no-results"><h3>Qualcosa non ha funzionato</h3>
    <p>${esc(err.message || err)}</p><p><a class="btn" href="#/">Torna alla home</a></p></div>`;
}

function highlightText(text, terms) {
  if (!text) return '';
  if (!terms || !terms.length) return esc(text);
  const cleaned = terms.filter(Boolean).slice(0, 24)
    .map(t => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  if (!cleaned.length) return esc(text);
  let re;
  try { re = new RegExp('(' + cleaned.join('|') + ')', 'gi'); } catch (_) { return esc(text); }
  let out = '', last = 0, m;
  while ((m = re.exec(text)) !== null) {
    out += esc(text.slice(last, m.index)) + '<mark>' + esc(m[0]) + '</mark>';
    last = m.index + m[0].length;
    if (m[0].length === 0) re.lastIndex++;
  }
  return out + esc(text.slice(last));
}

function authorLinks(authors, sep = ', ') {
  if (!authors || !authors.length) return '<span class="faint">Autore non indicato</span>';
  return authors.map(a => `<a href="#/autore/${a.id}">${esc(a.name)}</a>`).join(sep);
}
function categoryLinks(cats) {
  if (!cats || !cats.length) return '<span class="faint">Senza categoria</span>';
  return cats.map(c => `<a class="chip" href="#/categoria/${c.id}">${esc(c.name)}</a>`).join('');
}

/* ---------- navigation --------------------------------------------------- */
function navigate(hash) {
  if (location.hash === hash) router();
  else location.hash = hash;
}
function searchHash(state, includePage = true) {
  const p = new URLSearchParams();
  if (state.q) p.set('q', state.q);
  if (state.mode && state.mode !== 'any') p.set('mode', state.mode);
  if (state.prefix) p.set('prefix', '1');
  if (state.fulltext === false) p.set('fulltext', '0');
  if (state.sort && state.sort !== 'relevance') p.set('sort', state.sort);
  if (state.years.length) p.set('years', state.years.join(','));
  if (state.cats.length) p.set('cats', state.cats.join(','));
  if (state.authors.length) p.set('authors', state.authors.join(','));
  if (state.rubs.length) p.set('rubriche', state.rubs.join(','));
  if (includePage && state.page > 1) p.set('page', state.page);
  const q = p.toString();
  return '#/cerca' + (q ? '?' + q : '');
}

/* ---------- header ------------------------------------------------------- */
const menuBtn = document.getElementById('menubtn');
const mainnav = document.getElementById('mainnav');
menuBtn.addEventListener('click', () => {
  const open = mainnav.classList.toggle('open');
  menuBtn.setAttribute('aria-expanded', String(open));
});
mainnav.addEventListener('click', e => {
  if (e.target.closest('a')) {
    mainnav.classList.remove('open');
    menuBtn.setAttribute('aria-expanded', 'false');
  }
});
document.addEventListener('keydown', e => {
  if (e.key === '/' && !/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName)) {
    e.preventDefault();
    const input = document.querySelector('.search-page input[type="search"], .hero input[type="search"]');
    if (input) input.focus();
    else navigate('#/cerca');
  }
});

/* ---------- home --------------------------------------------------------- */
async function homeView() {
  app.innerHTML = loading();
  try {
    const [stats, volumes] = await Promise.all([getStats(), getVolumes()]);
    const lastYears = volumes.slice(-2).map(v => v.year);
    const issueLists = await Promise.all(lastYears.map(y => jget('/api/issues?year=' + y)));
    const recent = issueLists.flat().sort((a, b) => b.year - a.year || b.number - a.number).slice(0, 6);
    const covers = ['000', '150', '320', '500'];

    app.innerHTML = `
    <section class="hero">
      <div class="hero-inner">
        <div>
          <p class="eyebrow">L'archivio completo · 1968–2010</p>
          <h1>Tutta la scienza, <em>in un solo posto</em>.</h1>
          <p class="lede">${num(stats.issues)} numeri de <i>Le Scienze</i>, ${num(stats.articles)}
            articoli e oltre quarant'anni di idee: cerca per parola, autore, categoria o anno.</p>
          <form class="searchbox" id="heroForm" role="search">
            <div class="field">
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
              <input type="search" name="q" placeholder="Cerca un articolo, un autore, un tema…" autocomplete="off" aria-label="Cerca nell'archivio">
            </div>
            <button type="submit">Cerca</button>
          </form>
          <div class="hero-stats">
            <div class="hero-stat"><strong>${num(stats.issues)}</strong><span>numeri</span></div>
            <div class="hero-stat"><strong>${num(stats.articles)}</strong><span>articoli</span></div>
            <div class="hero-stat"><strong>${stats.last_year - stats.first_year + 1}</strong><span>anni</span></div>
            <div class="hero-stat"><strong>${num(stats.authors)}</strong><span>autori</span></div>
          </div>
        </div>
        <div class="cover-fan" aria-hidden="true">
          ${covers.map(c => `<img src="/covers/${c}.jpg" alt="">`).join('')}
        </div>
      </div>
    </section>

    <section class="section">
      <div class="wrap">
        <div class="section-head">
          <div><p class="eyebrow">Da dove iniziare</p><h2>Tre modi per esplorare</h2></div>
        </div>
        <div class="tiles">
          <a class="tile" href="#/volumi">
            <div class="num">01</div><h3>Tutti i volumi</h3>
            <p>Sfoglia le 501 copertine, anno per anno, e apri l'indice completo di ogni numero.</p>
            <span class="go">Sfoglia l'archivio</span>
          </a>
          <a class="tile" href="#/autori">
            <div class="num">02</div><h3>Gli autori</h3>
            <p>${num(stats.authors)} firme, dalle penne storiche ai ricercatori di oggi. Tutti gli articoli di ciascuno.</p>
            <span class="go">Cerca un autore</span>
          </a>
          <a class="tile" href="#/categorie">
            <div class="num">03</div><h3>Le categorie</h3>
            <p>Dalla paleontologia alle nanotecnologie: ${stats.categories} ambiti disciplinari per tema.</p>
            <span class="go">Esplora i temi</span>
          </a>
        </div>
      </div>
    </section>

    <section class="section">
      <div class="wrap">
        <div class="section-head">
          <div><p class="eyebrow">La linea del tempo</p><h2>Un anno alla volta</h2></div>
          <a class="link-arrow" href="#/volumi">Tutti i volumi</a>
        </div>
        <div class="year-ribbon">
          ${volumes.map(v => `<a href="#/anno/${v.year}">${v.year}<span class="n">${v.articles}</span></a>`).join('')}
        </div>
      </div>
    </section>

    <section class="section">
      <div class="wrap">
        <div class="section-head">
          <div><p class="eyebrow">Appena pubblicati</p><h2>Gli ultimi numeri</h2></div>
        </div>
        <div class="issues-grid">
          ${recent.map(i => issueCard(i)).join('')}
        </div>
      </div>
    </section>

    <section class="section">
      <div class="wrap">
        <div class="callout">
          <p style="margin:0"><b>Un archivio ritrovato.</b> Questo sito è un clone moderno del programma
          di ricerca che accompagnava i due DVD de <i>Le Scienze — 500 Numeri</i>. I testi e i PDF sono
          quelli originali; la ricerca è stata ricostruita da zero e non richiede più Flash, un
          vecchio sistema operativo o il cambio di disco. <a class="link-arrow" href="#/info">Scopri come funziona</a></p>
        </div>
      </div>
    </section>`;

    $('#heroForm').addEventListener('submit', e => {
      e.preventDefault();
      const q = e.target.q.value.trim();
      navigate('#/cerca' + (q ? '?q=' + encodeURIComponent(q) : ''));
    });
  } catch (err) {
    app.innerHTML = errorBox(err);
  }
}

function issueCard(i) {
  return `<a class="issue-card" href="#/numero/${i.id}">
    <div class="coverwrap">${i.cover ? `<img src="${i.cover}" alt="Copertina ${cap(i.month)} ${i.year}" loading="lazy">` : ''}</div>
    <div class="cap"><strong>${cap(i.month)} ${i.year}</strong><span>N° ${i.number} · ${i.articles} articoli</span></div>
  </a>`;
}

/* ---------- search ------------------------------------------------------- */
function readSearchParams(params) {
  const list = k => (params.get(k) || '').split(',').filter(Boolean).map(Number);
  return {
    q: params.get('q') || '',
    mode: params.get('mode') || 'any',
    prefix: params.get('prefix') === '1',
    fulltext: params.get('fulltext') !== '0',
    sort: params.get('sort') || 'relevance',
    years: list('years'),
    cats: list('cats'),
    authors: list('authors'),
    rubs: list('rubriche'),
    page: Math.max(1, Number(params.get('page')) || 1),
    per: 20,
  };
}

async function searchView(params) {
  app.innerHTML = loading();
  try {
    const [authors, categories, rubriche, volumes] = await Promise.all([
      getAuthors(), getCategories(), getRubriche(), getVolumes(),
    ]);
    const S = readSearchParams(params);
    const authorsById = new Map(authors.map(a => [a.id, a]));
    const catsById = new Map(categories.map(c => [c.id, c]));

    const state = {
      S, authors, categories, rubriche, authorsById, catsById,
      filteredAuthors: authors.slice(0, 120),
      results: null,
    };

    app.innerHTML = `
    <section class="search-page">
      <div class="wrap">
        <div class="search-top">
          <p class="eyebrow">Motore di ricerca</p>
          <h1>Cerca nell'archivio</h1>
        </div>
        <div class="search-layout">
          <aside class="filters" id="filters">
            <div class="filter-head"><strong>Filtri</strong><button type="button" id="resetFilters">Azzera</button></div>

            <div class="fgroup">
              <h4>Anni <span class="count">${volumes.length}</span></h4>
              <div class="yearpick" id="yearpick">
                ${volumes.map(v => `<button type="button" data-year="${v.year}" class="${S.years.includes(v.year) ? 'on' : ''}" title="${v.articles} articoli">${v.year}</button>`).join('')}
              </div>
            </div>

            <div class="fgroup">
              <h4>Categorie <span class="count">${categories.length}</span></h4>
              <div class="checklist" id="catlist">
                ${categories.map(c => `<label title="${esc(c.name)}">
                  <input type="checkbox" data-cat="${c.id}" ${S.cats.includes(c.id) ? 'checked' : ''}>
                  <span>${esc(c.name)}</span><span class="n">${c.n}</span>
                </label>`).join('')}
              </div>
            </div>

            <div class="fgroup">
              <h4>Autori <span class="count">${authors.length}</span></h4>
              <div class="selected-authors" id="selectedAuthors"></div>
              <div class="authorpick">
                <input type="text" id="authorFilter" placeholder="Filtra per nome…" autocomplete="off">
                <div class="authorlist" id="authorlist"></div>
              </div>
            </div>

            <div class="fgroup">
              <h4>Rubriche</h4>
              <div class="checklist">
                ${rubriche.map(r => `<label>
                  <input type="checkbox" data-rub="${r.id}" ${S.rubs.includes(r.id) ? 'checked' : ''}>
                  <span>${esc(r.name)}</span><span class="n">${r.n}</span>
                </label>`).join('')}
              </div>
            </div>
          </aside>

          <section class="search-main">
            <form id="searchForm" role="search" autocomplete="off">
              <div class="searchbar-row">
                <div class="searchbox">
                  <div class="field">
                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
                    <input type="search" name="q" value="${esc(S.q)}" placeholder="Parole, frase o titolo…" aria-label="Testo da cercare">
                  </div>
                  <button type="submit">Cerca</button>
                </div>
                <button class="btn filter-toggle" type="button" id="filterToggle" style="display:none">Filtri</button>
              </div>

              <div class="modebar">
                <div class="segmented" role="radiogroup" aria-label="Tipo di ricerca">
                  <label><input type="radio" name="mode" value="any" ${S.mode === 'any' ? 'checked' : ''}><span>Almeno una parola</span></label>
                  <label><input type="radio" name="mode" value="all" ${S.mode === 'all' ? 'checked' : ''}><span>Tutte le parole</span></label>
                  <label><input type="radio" name="mode" value="phrase" ${S.mode === 'phrase' ? 'checked' : ''}><span>Frase esatta</span></label>
                </div>
                <div class="checks">
                  <label><input type="checkbox" name="prefix" ${S.prefix ? 'checked' : ''}> Ricerca approssimativa</label>
                  <label><input type="checkbox" name="fulltext" ${S.fulltext ? 'checked' : ''}> Cerca nel testo completo</label>
                </div>
              </div>
            </form>

            <div id="resultsArea"></div>
          </section>
        </div>
      </div>
    </section>`;

    const els = {
      form: $('#searchForm'),
      results: $('#resultsArea'),
      filters: $('#filters'),
      selectedAuthors: $('#selectedAuthors'),
      authorFilter: $('#authorFilter'),
      authorList: $('#authorlist'),
    };

    /* --- filtri --- */
    function syncFilterUI() {
      $$('[data-year]').forEach(b => b.classList.toggle('on', S.years.includes(Number(b.dataset.year))));
      $$('[data-cat]').forEach(i => { i.checked = S.cats.includes(Number(i.dataset.cat)); });
      $$('[data-rub]').forEach(i => { i.checked = S.rubs.includes(Number(i.dataset.rub)); });
      renderSelectedAuthors();
    }

    function renderSelectedAuthors() {
      els.selectedAuthors.innerHTML = S.authors.map(id => {
        const a = authorsById.get(id);
        return a ? `<span class="chip solid">${esc(a.name)}<button type="button" data-remove-author="${id}" aria-label="Rimuovi">×</button></span>` : '';
      }).join('');
    }

    function renderAuthorList(filter = '') {
      const f = normalize(filter);
      let list = authors;
      if (f) list = authors.filter(a => normalize(a.name).includes(f));
      list = list.slice(0, 120);
      state.filteredAuthors = list;
      els.authorList.innerHTML = list.length
        ? list.map(a => `<button type="button" data-add-author="${a.id}">
            <span>${esc(a.name)}</span><span class="n">${a.n}</span></button>`).join('')
        : `<div class="empty-note">Nessun autore trovato</div>`;
    }

    function activeFilterChips() {
      const out = [];
      S.years.forEach(y => out.push(`<button class="chip" data-remove-year="${y}">${y} <b>×</b></button>`));
      S.cats.forEach(id => {
        const c = catsById.get(id); if (c) out.push(`<button class="chip" data-remove-cat="${id}">${esc(c.name)} <b>×</b></button>`);
      });
      S.authors.forEach(id => {
        const a = authorsById.get(id); if (a) out.push(`<button class="chip" data-remove-author2="${id}">${esc(a.name)} <b>×</b></button>`);
      });
      S.rubs.forEach(id => {
        const r = rubriche.find(x => x.id === id); if (r) out.push(`<button class="chip" data-remove-rub="${id}">${esc(r.name)} <b>×</b></button>`);
      });
      return out.join('');
    }

    /* --- ricerca --- */
    function readForm() {
      S.q = els.form.q.value.trim();
      S.mode = els.form.mode.value;
      S.prefix = els.form.prefix.checked;
      S.fulltext = els.form.fulltext.checked;
      S.sort = $('#sortSel')?.value || S.sort;
      return S;
    }

    function hasCriteria() {
      return !!(S.q || S.years.length || S.cats.length || S.authors.length || S.rubs.length);
    }

    function syncUrl() {
      history.replaceState(null, '', searchHash(S));
    }

    async function runSearch() {
      readForm();
      S.page = S.page || 1;
      syncUrl();
      if (!hasCriteria()) {
        els.results.innerHTML = `
          <div class="no-results" style="text-align:left;padding:38px 30px">
            <h3>Da dove vuoi cominciare?</h3>
            <p>Scrivi una parola nel campo qui sopra oppure scegli un anno, una categoria o un autore
               dalla colonna dei filtri. Puoi combinare più filtri tra loro.</p>
            <p class="small muted">Suggerimenti: <a href="#/cerca?q=intelligenza%20artificiale">intelligenza artificiale</a> ·
              <a href="#/cerca?q=clima">clima</a> · <a href="#/cerca?q=neuroscienze">neuroscienze</a> ·
              <a href="#/cerca?q=matematica">matematica</a></p>
          </div>`;
        return;
      }
      els.results.innerHTML = loading('Ricerca in corso…');
      const qp = new URLSearchParams();
      if (S.q) qp.set('q', S.q);
      if (S.mode !== 'any') qp.set('mode', S.mode);
      if (S.prefix) qp.set('prefix', '1');
      if (!S.fulltext) qp.set('fulltext', '0');
      if (S.sort !== 'relevance') qp.set('sort', S.sort);
      if (S.years.length) qp.set('years', S.years.join(','));
      if (S.cats.length) qp.set('cats', S.cats.join(','));
      if (S.authors.length) qp.set('authors', S.authors.join(','));
      if (S.rubs.length) qp.set('rubriche', S.rubs.join(','));
      qp.set('per', S.per);
      qp.set('page', S.page);

      try {
        const data = await jget('/api/search?' + qp.toString());
        state.results = data;
        renderResults(data, S);
      } catch (err) {
        els.results.innerHTML = errorBox(err);
      }
    }

    function renderResults(data, S) {
      const chips = activeFilterChips();
      const resultHtml = data.results.length
        ? data.results.map(a => resultCard(a, data.terms)).join('')
        : `<div class="no-results"><h3>Nessun risultato</h3>
             <p>Prova con meno parole, con la ricerca approssimativa, oppure allarga i filtri.</p></div>`;

      els.results.innerHTML = `
        <div class="results-bar">
          <div class="results-count">
            <strong>${num(data.total)}</strong> ${data.total === 1 ? 'risultato' : 'risultati'}
            <span class="faint"> · ${data.took_ms} ms</span>
          </div>
          <div class="results-tools">
            <label class="small muted" for="sortSel">Ordina</label>
            <select id="sortSel">
              <option value="relevance" ${S.sort === 'relevance' ? 'selected' : ''}>Rilevanza</option>
              <option value="newest" ${S.sort === 'newest' ? 'selected' : ''}>Più recenti</option>
              <option value="oldest" ${S.sort === 'oldest' ? 'selected' : ''}>Più antichi</option>
              <option value="title" ${S.sort === 'title' ? 'selected' : ''}>Titolo A–Z</option>
            </select>
          </div>
        </div>
        ${chips ? `<div class="active-filters">${chips}</div>` : ''}
        ${resultHtml}
        ${pager(data)}`;

      $('#sortSel')?.addEventListener('change', e => {
        S.sort = e.target.value;
        S.page = 1;
        runSearch();
      });
    }

    /* --- eventi --- */
    els.form.addEventListener('submit', e => { e.preventDefault(); S.page = 1; runSearch(); });
    $$('input[name="mode"]', els.form).forEach(r => r.addEventListener('change', () => { S.page = 1; runSearch(); }));
    els.form.prefix.addEventListener('change', () => { S.page = 1; runSearch(); });
    els.form.fulltext.addEventListener('change', () => { S.page = 1; runSearch(); });

    $('#yearpick').addEventListener('click', e => {
      const b = e.target.closest('[data-year]'); if (!b) return;
      const y = Number(b.dataset.year);
      S.years = S.years.includes(y) ? S.years.filter(x => x !== y) : [...S.years, y];
      S.page = 1; syncFilterUI(); runSearch();
    });

    $('#catlist').addEventListener('change', e => {
      const c = e.target.closest('[data-cat]'); if (!c) return;
      const id = Number(c.dataset.cat);
      S.cats = e.target.checked ? [...S.cats, id] : S.cats.filter(x => x !== id);
      S.page = 1; syncFilterUI(); runSearch();
    });

    $$('[data-rub]').forEach(i => i.addEventListener('change', () => {
      const id = Number(i.dataset.rub);
      S.rubs = i.checked ? [...S.rubs, id] : S.rubs.filter(x => x !== id);
      S.page = 1; syncFilterUI(); runSearch();
    }));

    $('#authorFilter').addEventListener('input', debounce(e => renderAuthorList(e.target.value), 120));
    els.authorList.addEventListener('click', e => {
      const b = e.target.closest('[data-add-author]'); if (!b) return;
      const id = Number(b.dataset.addAuthor);
      if (!S.authors.includes(id)) S.authors = [...S.authors, id];
      S.page = 1; syncFilterUI(); runSearch();
    });

    els.results.addEventListener('click', e => {
      const rem = (attr, key) => {
        const b = e.target.closest(`[${attr}]`);
        if (!b) return false;
        const v = Number(b.getAttribute(attr));
        S[key] = S[key].filter(x => x !== v);
        S.page = 1;
        return true;
      };
      if (rem('data-remove-year', 'years') || rem('data-remove-cat', 'cats') ||
          rem('data-remove-author2', 'authors') || rem('data-remove-rub', 'rubs')) {
        syncFilterUI(); runSearch(); return;
      }
      const p = e.target.closest('[data-page]');
      if (p) {
        const n = Number(p.dataset.page);
        if (n >= 1 && n <= (state.results?.pages || 1) && n !== S.page) {
          S.page = n; runSearch();
          document.querySelector('.search-main')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
        }
      }
    });

    els.selectedAuthors.addEventListener('click', e => {
      const b = e.target.closest('[data-remove-author]'); if (!b) return;
      const id = Number(b.dataset.removeAuthor);
      S.authors = S.authors.filter(x => x !== id);
      S.page = 1; syncFilterUI(); runSearch();
    });

    $('#resetFilters').addEventListener('click', () => {
      S.years = []; S.cats = []; S.authors = []; S.rubs = [];
      S.page = 1; syncFilterUI(); runSearch();
    });

    $('#filterToggle').addEventListener('click', () => els.filters.classList.toggle('open'));

    // init
    syncFilterUI();
    renderAuthorList('');
    runSearch();
  } catch (err) {
    app.innerHTML = errorBox(err);
  }
}

function resultCard(a, terms) {
  const summary = a.abstract
    ? `<p class="abs">${highlightText(truncate(a.abstract, 330), terms)}</p>`
    : `<p class="abs faint">Nessun abstract disponibile.</p>`;
  const snip = a.snippet ? `<p class="snip">${a.snippet}</p>` : '';
  const href = `#/articolo/${a.id}`;
  return `<article class="result">
    <a class="result-cover" href="${href}" tabindex="-1" aria-hidden="true">
      <img src="${a.cover}" alt="" loading="lazy">
    </a>
    <div>
      <h3><a href="${href}">${highlightText(a.title, terms)}</a></h3>
      <div class="meta">${authorLinks(a.authors)}</div>
      <div class="meta" style="margin-top:4px">${a.categories.map(c => `<a href="#/categoria/${c.id}">${esc(c.name)}</a>`).join(' · ')}</div>
      ${summary}${snip}
    </div>
    <div class="result-side">
      <div class="date">${fmtIssue(a)}</div>
      <div class="badge ${a.iso === 2 ? 'blue' : ''}">DVD ${a.iso}</div>
      ${a.body_len ? `<div class="badge green">testo integrale</div>` : ''}
    </div>
  </article>`;
}

function pager(data) {
  if (data.pages <= 1) return '';
  const cur = data.page, last = data.pages;
  const pages = new Set([1, last, cur - 1, cur, cur + 1]);
  for (let i = 2; i <= 3; i++) pages.add(i);
  for (let i = last - 2; i <= last - 1; i++) pages.add(i);
  const list = [...pages].filter(n => n >= 1 && n <= last).sort((a, b) => a - b);
  let html = `<div class="pager">
    <button data-page="${cur - 1}" ${cur <= 1 ? 'disabled' : ''} aria-label="Pagina precedente">←</button>`;
  let prev = 0;
  for (const n of list) {
    if (n - prev > 1) html += `<span class="dots">…</span>`;
    html += `<button data-page="${n}" class="${n === cur ? 'on' : ''}">${n}</button>`;
    prev = n;
  }
  html += `<button data-page="${cur + 1}" ${cur >= last ? 'disabled' : ''} aria-label="Pagina successiva">→</button></div>`;
  return html;
}

/* ---------- volumi ------------------------------------------------------- */
async function volumesView() {
  app.innerHTML = loading();
  try {
    const volumes = await getVolumes();
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="page-head">
        <p class="eyebrow">Tutti i volumi</p>
        <h1>Dal 1968 al 2010</h1>
        <p class="lede">Dal primo numero del 1968 all'aprile 2010. Scegli un anno per sfogliare
          le copertine e aprire l'indice completo di ogni numero.</p>
      </div>
      <div class="year-grid">
        ${volumes.map(v => `
          <a class="year-card" href="#/anno/${v.year}">
            <div class="yy">${v.year}<small>${v.issues} n.</small></div>
            <div class="meta">${num(v.articles)} articoli</div>
            <div class="covers">${coverForYear(v).map(c => `<img src="${c}" alt="" loading="lazy">`).join('')}</div>
          </a>`).join('')}
      </div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

function coverForYear(v) {
  // il primo numero dell'anno è un buon indicatore; 3 copertine ravvicinate
  const first = (v.first_id ?? 0) - 1;
  return [first, first + 1, first + 2].filter(n => n >= 0 && n <= 500).map(n => `/covers/${String(n).padStart(3, '0')}.jpg`);
}

async function yearView(year) {
  app.innerHTML = loading();
  try {
    const [issues, volumes] = await Promise.all([jget('/api/issues?year=' + year), getVolumes()]);
    const idx = volumes.findIndex(v => v.year === year);
    const prev = volumes[idx - 1], next = volumes[idx + 1];
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="breadcrumb"><a href="#/volumi">Tutti i volumi</a><span class="sep">/</span><span>${year}</span></div>
      <div class="page-head" style="display:flex;justify-content:space-between;align-items:flex-end;gap:20px;flex-wrap:wrap">
        <div><p class="eyebrow">Annata</p><h1>${year}</h1>
          <p class="lede">${issues.length} numeri · ${num(issues.reduce((s, i) => s + i.articles, 0))} articoli</p></div>
        <div style="display:flex;gap:8px">
          ${prev ? `<a class="btn" href="#/anno/${prev.year}">← ${prev.year}</a>` : ''}
          ${next ? `<a class="btn" href="#/anno/${next.year}">${next.year} →</a>` : ''}
        </div>
      </div>
      <div class="issues-grid">
        ${issues.map(i => issueCard(i)).join('')}
      </div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

/* ---------- numero ------------------------------------------------------- */
async function issueView(id) {
  app.innerHTML = loading();
  try {
    const issue = await jget('/api/issue/' + id);
    const rows = issue.articles.map((a, n) => `
      <article class="artrow">
        <div class="idx">${a.seq === 1000 ? 'M' : n + 1}</div>
        <div>
          ${a.rubrica && a.rubrica !== 'Articoli' ? `<span class="rubrica">${esc(a.rubrica)}</span>` : ''}
          <h3><a href="#/articolo/${a.id}">${esc(a.title)}</a></h3>
          <div class="small muted">${authorLinks(a.authors)}</div>
          <div class="small" style="margin-top:3px">${a.categories.map(c => `<a href="#/categoria/${c.id}">${esc(c.name)}</a>`).join(' · ')}</div>
          ${a.abstract ? `<p class="abs">${esc(truncate(a.abstract, 260))}</p>` : ''}
        </div>
        <div class="side">
          ${a.has_body ? '<span class="badge green">testo</span> ' : ''}
          <span class="badge">DVD ${a.iso}</span>
        </div>
      </article>`).join('');

    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="breadcrumb">
        <a href="#/volumi">Tutti i volumi</a><span class="sep">/</span>
        <a href="#/anno/${issue.year}">${issue.year}</a><span class="sep">/</span>
        <span>N° ${issue.number}</span>
      </div>
      <div class="issue-hero">
        <div>
          ${issue.cover ? `<a class="bigcover" href="${issue.cover}" target="_blank" rel="noopener"><img src="${issue.cover}" alt="Copertina ${cap(issue.month)} ${issue.year}"></a>` : ''}
        </div>
        <div>
          <p class="eyebrow">Le Scienze · ${issue.year}</p>
          <h1>${cap(issue.month)} ${issue.year}</h1>
          <p class="issue-meta">Numero <b>${issue.number}</b> · ${issue.articles.length} articoli</p>
          <p>L'indice completo di questo numero. Clicca su un titolo per leggere l'abstract,
             il testo OCR e il PDF originale.</p>
        </div>
      </div>
      <div class="artlist">${rows || '<p class="muted">Nessun articolo indicizzato per questo numero.</p>'}</div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

/* ---------- articolo ----------------------------------------------------- */

/* ---------- arricchimento LLM ------------------------------------------- */

const AI_DOCS = 'https://openrouter.ai/keys';

function aiBusyStatus(s) {
  return ['queued', 'cleaning', 'updating', 'figures', 'composing'].includes(s);
}

function aiBarPct(e) {
  return e && e.total > 0 ? Math.max(5, Math.min(100, Math.round(100 * e.done / e.total))) : 5;
}

function aiUSD(v) {
  const n = Number(v) || 0;
  return '$' + n.toLocaleString('it-IT', {
    minimumFractionDigits: n < 1 ? 3 : 2,
    maximumFractionDigits: 4,
  });
}

function aiCents(v) {
  const c = (Number(v) || 0) * 100;
  if (c <= 0) return '0 ¢';
  if (c < 0.1) return '<0,1 ¢';
  return c.toLocaleString('it-IT', { maximumFractionDigits: c < 1 ? 2 : 1 }) + ' ¢';
}

/* Cronologia degli articoli già riletti con l'IA su questa edizione. */
async function aiHistoryLoad() {
  const box = $('#aiHistory');
  if (!box) return;
  let data;
  try {
    data = await jget('/api/ai/history?limit=30');
  } catch (e) {
    box.innerHTML = `<p class="small muted" style="margin:0">Cronologia non disponibile: ${esc(e.message)}</p>`;
    return;
  }
  const items = (data && data.items) || [];
  if (!items.length) {
    box.innerHTML = '<p class="small muted" style="margin:0">Nessun articolo ancora riletto con l\'IA su questa edizione.</p>';
    return;
  }
  box.innerHTML = `<div class="ai-history">${items.map(aiHistoryItem).join('')}</div>` +
    (data.total > items.length
      ? `<p class="small muted" style="margin:10px 0 0">Mostrati ${items.length} di ${num(data.total)}.</p>`
      : '');
}

function aiHistoryItem(it) {
  const bits = [`${it.year} · N° ${it.number}`];
  if (it.created) bits.push(new Date(it.created).toLocaleDateString('it-IT'));
  if (it.figures) bits.push(it.figures + (it.figures === 1 ? ' figura' : ' figure'));
  if (it.cost_usd > 0) bits.push(aiUSD(it.cost_usd));
  return `<a class="ai-history-item" href="#/articolo/${it.article_id}">
    <span class="ai-history-title">${esc(it.title)}</span>
    <span class="ai-history-meta">${bits.join(' · ')}</span>
  </a>`;
}

function aiRate(v) {
  return '$' + (Number(v) || 0).toLocaleString('it-IT', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 4,
  }) + '/M token';
}

function aiUsageRows(e) {
  const u = (e && e.meta && e.meta.usage) || {};
  if (!u.requests) {
    return `<p class="small muted">Il provider non ha restituito dati di consumo per questa elaborazione.</p>`;
  }
  const full = u.costed_requests >= u.requests;
  const partial = u.costed_requests > 0 && !full;
  const cost = full ? aiUSD(u.cost_usd)
    : partial ? aiUSD(u.cost_usd) + ` <span class="small muted">(parziale: ${u.costed_requests}/${u.requests} chiamate)</span>`
    : '<b>non riportato dal provider</b>';
  return `<div class="cost-table">
      <div class="cost-row"><span>Costo effettivo</span><span>${cost}</span></div>
      <div class="cost-row"><span>Token in ingresso</span><span>${num(u.prompt_tokens || 0)}</span></div>
      <div class="cost-row"><span>Token in uscita</span><span>${num(u.completion_tokens || 0)}</span></div>
      <div class="cost-row"><span>Chiamate al provider</span><span>${num(u.requests || 0)}</span></div>
    </div>
    ${full ? '' : '<p class="small muted">Il costo non è disponibile per tutte le chiamate: qui non viene stimato né inventato.</p>'}`;
}

function openUsageModal(e) {
  const wrap = openModal('ai-modal-sm');
  const card = wrap.firstElementChild;
  card.setAttribute('aria-label', 'Costo effettivo');
  card.innerHTML = `<div class="ai-modal-head">
      <span class="ai-badge">AI</span>
      <h3>Costo effettivo</h3>
      <button class="ai-modal-close" type="button" aria-label="Chiudi">×</button>
    </div>
    <div class="ai-modal-body">
      <p class="small muted">Dati di consumo reali restituiti dal provider per questa elaborazione, non una simulazione.</p>
      ${aiUsageRows(e)}
      <div class="ai-form-actions"><span class="ai-spacer"></span><button class="btn ghost" type="button" id="costClose">Chiudi</button></div>
    </div>`;
  $('.ai-modal-close', card).onclick = closeAiModal;
  $('#costClose', card).onclick = closeAiModal;
}

function aiPrepHtml(e) {
  return `<div class="ai-prep">
    <div class="spinner"></div>
    <h3>Rilettura AI in corso…</h3>
    <p id="aiStep">${esc((e && e.step) || 'in coda')}</p>
    <div class="ai-bar"><span id="aiBar" style="width:${aiBarPct(e)}%"></span></div>
    <p class="small muted">Il testo OCR originale resta disponibile e non viene modificato. Puoi continuare a leggere l’originale o aprire il PDF: la preparazione prosegue qui.</p>
    <div class="ai-prep-actions">
      <button class="btn" type="button" id="aiOriginal">Leggi l’originale</button>
    </div>
  </div>`;
}

function aiIdleBanner(noKey, images) {
  const what = images
    ? 'corregge gli errori OCR, aggiunge un aggiornamento con fonti e rigenera le figure originali'
    : 'corregge gli errori OCR e aggiunge un aggiornamento con fonti';
  return `<div class="ai-banner">
    <span class="ai-badge">AI</span>
    <span><b>Rilettura AI</b> <span class="small muted">${what}. È a pagamento: la stima arriva prima di partire.</span></span>
    <span class="ai-spacer"></span>
    ${noKey ? '<span class="ai-need">chiave non configurata</span>' : ''}
    <button class="btn primary" type="button" id="aiStart">${noKey ? 'Configura e continua' : 'Rilettura AI'}</button>
  </div>`;
}

function aiReadyBanner(e) {
  const m = (e && e.meta) || {};
  const bits = [];
  if (m.figures) bits.push(m.figures + (m.figures === 1 ? ' figura' : ' figure'));
  bits.push((m.notes || 0) + (m.notes === 1 ? ' aggiornamento' : ' aggiornamenti'));
  if (m.created) bits.push(new Date(m.created).toLocaleDateString('it-IT'));
  const hasUsage = m.usage && m.usage.requests > 0;
  return `<div class="ai-banner ai-ready">
    <span class="ai-badge">Testo AI</span>
    <span class="small muted">${bits.join(' · ')}</span>
    <span class="ai-spacer"></span>
    ${hasUsage ? '<button class="btn ghost" type="button" id="aiCost">Costo effettivo</button>' : ''}
    <button class="btn ghost" type="button" id="aiToggle" data-mode="enhanced">Originale</button>
  </div>`;
}

function aiErrorBanner(msg) {
  return `<div class="ai-banner ai-error"><b>Rilettura AI non riuscita.</b> <span class="small">${esc(msg || '')}</span><span class="ai-spacer"></span><button class="btn" type="button" id="aiRetry">Riprova</button></div>`;
}

function renderExports(id, aiReady, pdfAvailable) {
  const slot = $('#exportSlot');
  if (!slot) return;
  const link = (variant, fmt, label) =>
    `<a role="menuitem" href="/api/article/${id}/export?format=${fmt}&variant=${variant}" data-export="${variant}-${fmt}">${label}</a>`;
  slot.innerHTML = `<details class="export-menu">
    <summary class="btn export-toggle" aria-haspopup="menu">Esporta <span class="caret">▾</span></summary>
    <div class="export-dropdown" role="menu">
      <span class="export-group">Testo OCR originale</span>
      ${link('original', 'html', 'HTML')}
      ${link('original', 'md', 'Markdown')}
      ${link('original', 'txt', 'Testo semplice')}
      <a role="menuitem" target="_blank" rel="noopener" href="/api/article/${id}/print?variant=original">PDF (stampa)</a>
      ${pdfAvailable ? `<a role="menuitem" href="/pdf/${id}?download=1" data-export="pdf" data-filename="Le-Scienze-${id}.pdf">PDF originale</a>` : ''}
      ${aiReady ? `<span class="export-group">Versione AI</span>
        ${link('enhanced', 'html', 'HTML')}
        ${link('enhanced', 'md', 'Markdown')}
        ${link('enhanced', 'txt', 'Testo semplice')}
        <a role="menuitem" target="_blank" rel="noopener" href="/api/article/${id}/print?variant=enhanced">PDF (stampa)</a>` : ''}
    </div>
  </details>`;
}

function releaseExports() {
  const ex = window._exports || {};
  for (const k of Object.keys(ex)) {
    try { URL.revokeObjectURL(ex[k].url); } catch (_) {}
  }
  window._exports = {};
}

function cdFilename(res, fallback) {
  const cd = res.headers.get('Content-Disposition') || '';
  const m = /filename="?([^";]+)"?/i.exec(cd);
  return m ? m[1] : fallback;
}

async function downloadExport(key, url, fallbackName) {
  let item = (window._exports || {})[key];
  if (!item) {
    try {
      const r = await fetch(url, { credentials: 'same-origin' });
      if (!r.ok) {
        let msg = 'HTTP ' + r.status;
        try { const e = await r.json(); msg = e.error || msg; } catch (_) {}
        throw new Error(msg);
      }
      item = {
        url: URL.createObjectURL(await r.blob()),
        name: cdFilename(r, fallbackName),
      };
      window._exports[key] = item;
    } catch (e) {
      toast('Download non riuscito: ' + e.message);
      return;
    }
  }
  const a = document.createElement('a');
  a.href = item.url;
  a.download = item.name;
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
  toast('Download avviato: ' + item.name);
}

function closeAiModal() {
  const m = $('#aiModal');
  if (m) m.remove();
  document.body.style.overflow = '';
  if (window._aiModalEsc) {
    document.removeEventListener('keydown', window._aiModalEsc);
    window._aiModalEsc = null;
  }
}

function openModal(extraClass = '') {
  closeAiModal();
  const wrap = document.createElement('div');
  wrap.className = 'ai-modal';
  wrap.id = 'aiModal';
  wrap.innerHTML = `<div class="ai-modal-card ${extraClass}" role="dialog" aria-modal="true"></div>`;
  document.body.appendChild(wrap);
  document.body.style.overflow = 'hidden';
  wrap.addEventListener('click', e => { if (e.target === wrap) closeAiModal(); });
  window._aiModalEsc = e => { if (e.key === 'Escape') closeAiModal(); };
  document.addEventListener('keydown', window._aiModalEsc);
  return wrap;
}

function openOriginalModal(a, originalBody) {
  closeAiModal();
  const wrap = openModal();
  const card = wrap.firstElementChild;
  card.setAttribute('aria-label', 'Testo originale');
  card.classList.add('ai-modal-lg');
  card.innerHTML = `<div class="ai-modal-head">
      <span class="ai-badge">Originale OCR</span>
      <h3>${esc(a.title)}</h3>
      <button class="ai-modal-close" type="button" aria-label="Chiudi">×</button>
    </div>
    <div class="ai-modal-body">
      <p class="small muted">Testo OCR originale, non corretto né aggiornato. La versione AI, se disponibile, resta nella pagina principale.</p>
      <div class="body-text" id="aiOriginalText">${originalBody}</div>
    </div>`;
  $('.ai-modal-close', card).onclick = closeAiModal;
  document.body.style.overflow = 'hidden';
}

function fieldError(el, msg) {
  if (!el) return;
  el.textContent = msg || '';
  el.hidden = !msg;
}

function openKeyModal(onSaved) {
  const wrap = openModal('ai-modal-sm');
  const card = wrap.firstElementChild;
  card.setAttribute('aria-label', 'Configura OpenRouter');
  card.innerHTML = `<div class="ai-modal-head">
      <span class="ai-badge">AI</span>
      <h3>Configura OpenRouter</h3>
      <button class="ai-modal-close" type="button" aria-label="Chiudi">×</button>
    </div>
    <div class="ai-modal-body">
      <p>La rilettura AI usa un modello esterno: il testo dell’articolo (e, nell’edizione completa, le pagine del PDF) viene inviato a <b>OpenRouter</b> e al provider del modello. La funzione è a pagamento e parte solo quando la avvii tu.</p>
      <label class="field-label" for="aiKey">Chiave API OpenRouter</label>
      <div class="key-row">
        <input id="aiKey" type="password" autocomplete="off" spellcheck="false" placeholder="sk-or-v1-…">
        <button type="button" class="btn ghost sm" id="aiKeyShow">Mostra</button>
      </div>
      <p class="small muted">La chiave resta sul server, in un file leggibile solo dal servizio, e non viene mai mostrata o scritta nei log. Puoi revocarla quando vuoi dal sito OpenRouter.</p>
      <div class="ai-form-error" id="aiKeyErr" hidden></div>
      <div class="ai-form-actions">
        <a class="small" href="${AI_DOCS}" target="_blank" rel="noopener">Crea una chiave ↗</a>
        <span class="ai-spacer"></span>
        <button class="btn ghost" type="button" id="aiKeyCancel">Annulla</button>
        <button class="btn primary" type="button" id="aiKeySave">Verifica e salva</button>
      </div>
    </div>`;
  $('.ai-modal-close', card).onclick = closeAiModal;
  $('#aiKeyCancel', card).onclick = closeAiModal;

  const input = $('#aiKey', card);
  const err = $('#aiKeyErr', card);
  const btn = $('#aiKeySave', card);
  const show = $('#aiKeyShow', card);
  show.onclick = () => {
    input.type = input.type === 'password' ? 'text' : 'password';
    show.textContent = input.type === 'password' ? 'Mostra' : 'Nascondi';
  };
  const submit = async () => {
    const key = input.value.trim();
    if (!key) { fieldError(err, 'Incolla la chiave OpenRouter.'); return; }
    btn.disabled = true;
    btn.textContent = 'Verifica…';
    fieldError(err, '');
    try {
      const r = await jpost('/api/ai/key', { key });
      closeAiModal();
      if (r.warning) toast(r.warning);
      else toast('Chiave salvata');
      if (onSaved) onSaved(r);
    } catch (e) {
      fieldError(err, e.message);
      btn.disabled = false;
      btn.textContent = 'Verifica e salva';
    }
  };
  btn.onclick = submit;
  input.onkeydown = e => { if (e.key === 'Enter') { e.preventDefault(); submit(); } };
  setTimeout(() => input.focus(), 60);
}

async function openEstimateModal(a, opts, handlers) {
  const wrap = openModal('ai-modal-md');
  const card = wrap.firstElementChild;
  card.setAttribute('aria-label', 'Stima dei costi');
  card.innerHTML = `<div class="ai-modal-head">
      <span class="ai-badge">AI</span>
      <h3>Rilettura AI di «${esc(a.title)}»</h3>
      <button class="ai-modal-close" type="button" aria-label="Chiudi">×</button>
    </div>
    <div class="ai-modal-body" id="estBody"></div>`;
  $('.ai-modal-close', card).onclick = closeAiModal;
  const body = $('#estBody', card);
  let state = null;
  const options = { web: !!opts.web, images: !!opts.images };

  const refresh = async () => {
    body.innerHTML = loading('Calcolo della stima…');
    try {
      state = await jget(`/api/article/${a.id}/estimate?web=${options.web ? 1 : 0}&images=${options.images ? 1 : 0}`);
    } catch (e) {
      body.innerHTML = `<p class="ai-form-error">${esc(e.message)}</p>
        <div class="ai-form-actions"><span class="ai-spacer"></span><button class="btn ghost" type="button" id="estCancel">Chiudi</button></div>`;
      const c = $('#estCancel', body); if (c) c.onclick = closeAiModal;
      return;
    }
    if (state.cached) {
      body.innerHTML = `<p>Questa versione AI è <b>già in cache</b>: aprirla o esportarla non costa nulla.</p>
        <p class="small muted">Creata il ${state.created ? new Date(state.created).toLocaleString('it-IT') : '—'}${state.usage && state.usage.cost_usd ? ' · costo sostenuto ' + aiUSD(state.usage.cost_usd) : ''}.</p>
        <div class="ai-form-actions">
          <span class="ai-spacer"></span>
          <button class="btn ghost" type="button" id="estCancel">Chiudi</button>
          <button class="btn primary" type="button" id="estOpen">Mostra la versione AI</button>
        </div>`;
      $('#estCancel', body).onclick = closeAiModal;
      $('#estOpen', body).onclick = () => { closeAiModal(); if (handlers && handlers.onShowReady) handlers.onShowReady(); };
      return;
    }

    const lines = (state.lines || []).map(l => `<div class="est-line">
        <div><b>${esc(l.label)}</b>${l.note ? `<span class="small muted">${esc(l.note)}</span>` : ''}</div>
        <span class="est-amount">${aiCents(l.min)}${l.max > l.min * 1.01 ? '–' + aiCents(l.max) : ''}</span>
      </div>`).join('');
    const range = state.total_max > state.total_min * 1.01
      ? `${aiCents(state.total_min)}–${aiCents(state.total_max)}`
      : aiCents(state.total_max);
    const docs = {
      openrouter: 'prezzi aggiornati da OpenRouter',
      cache: 'prezzi dalla cache locale di OpenRouter',
      fallback: 'prezzi di riferimento (OpenRouter non raggiungibile)',
      unknown: 'prezzo del modello non disponibile: stima approssimativa',
    }[state.pricing_source] || '';
    const models = [
      `<div class="est-model"><div><b>Testo</b><span class="small muted">${state.images_available ? 'pulizia OCR e riconoscimento figure' : 'pulizia OCR'}</span></div><code>${esc(state.text_model || '—')}</code><span class="small muted">input ${aiRate(state.text_prices && state.text_prices.prompt_per_million)} · output ${aiRate(state.text_prices && state.text_prices.completion_per_million)}</span></div>`,
    ];
    if (options.web) {
      models.push(`<div class="est-model"><div><b>Editoriale</b><span class="small muted">aggiornamento e note con fonti</span></div><code>${esc(state.editor_model || state.text_model || '—')}</code><span class="small muted">input ${aiRate(state.editor_prices && state.editor_prices.prompt_per_million)} · output ${aiRate(state.editor_prices && state.editor_prices.completion_per_million)}</span></div>`);
    }
    if (state.images_available) {
      models.push(`<div class="est-model"><div><b>Immagini</b><span class="small muted">figure 1K rigenerate dal PDF</span></div><code>${esc(state.image_model || '—')}</code><span class="small muted">${aiUSD(state.image_unit_price || 0)} per figura</span></div>`);
    }
    if (options.web) {
      models.push(`<div class="est-model"><div><b>Ricerca web</b><span class="small muted">fonti per l'aggiornamento</span></div><code>plugin web del provider</code><span class="small muted">${state.editor_prices && state.editor_prices.web_search ? aiUSD(state.editor_prices.web_search) + ' per ricerca' : 'tariffa non riportata'}</span></div>`);
    }
    const imgToggle = state.images_available
      ? `<label class="est-opt"><input type="checkbox" id="estImages" ${options.images ? 'checked' : ''}> Rigenera le figure originali dal PDF</label>`
      : '';

    body.innerHTML = `<p class="small muted">Stima per <b>${num(state.chars)}</b> caratteri (${state.chunks} blocchi). Non è una fattura: OpenRouter addebita i token effettivi, in dollari.</p>
      <div class="est-models">${models.join('')}</div>
      <div class="est-opts">
        ${state.web_available ? `<label class="est-opt"><input type="checkbox" id="estWeb" ${options.web ? 'checked' : ''}> Aggiornamento con ricerca web e fonti</label>` : ''}
        ${imgToggle}
      </div>
      <div class="est-lines">${lines}</div>
      <div class="est-total"><span>Totale stimato</span><b>${range}</b><span class="small muted">${aiUSD(state.total_max)}</span></div>
      <p class="small muted">${docs}. La cache locale rende gratuiti i successivi accessi allo stesso articolo. A fine lavorazione potrai vedere il <b>costo effettivo</b> riportato da OpenRouter.</p>
      ${state.key_ready ? '' : '<p class="ai-form-error">Serve una chiave OpenRouter: la chiediamo prima di avviare.</p>'}
      <div class="ai-form-actions">
        <span class="ai-spacer"></span>
        <button class="btn ghost" type="button" id="estCancel">Annulla</button>
        <button class="btn primary" type="button" id="estGo">${state.key_ready ? 'Avvia · ' + range : 'Inserisci la chiave e avvia'}</button>
      </div>`;

    const webBox = $('#estWeb', body);
    if (webBox) webBox.onchange = () => { options.web = webBox.checked; refresh(); };
    const imgBox = $('#estImages', body);
    if (imgBox) imgBox.onchange = () => { options.images = imgBox.checked; refresh(); };
    $('#estCancel', body).onclick = closeAiModal;
    const go = $('#estGo', body);
    go.onclick = async () => {
      if (!state.key_ready) {
        closeAiModal();
        openKeyModal(() => openEstimateModal(a, options, handlers));
        return;
      }
      go.disabled = true;
      go.textContent = 'Avvio…';
      try {
        const snap = await jpost(`/api/article/${a.id}/enhance`, { web: options.web, images: options.images });
        closeAiModal();
        if (handlers && handlers.onStarted) handlers.onStarted(snap);
      } catch (e) {
        go.disabled = false;
        go.textContent = 'Riprova';
        const err = document.createElement('p');
        err.className = 'ai-form-error';
        err.textContent = e.message;
        body.appendChild(err);
      }
    };
  };

  refresh();
}

function setupEnhancement(a, originalBody, ai, pdfAvailable) {
  const panel = $('#aiPanel');
  const body = $('#bodyText');
  if (!panel || !body) return;

  const state = { ai: ai || null, html: null, timer: null };

  const stop = () => {
    if (state.timer) clearTimeout(state.timer);
    state.timer = null;
    window._aiTimer = null;
  };
  window._aiStop = stop;

  const note = $('#ocrNote');
  const setBody = (html, enhanced) => {
    body.innerHTML = html;
    if (note) note.hidden = !!enhanced;
  };

  const showReady = data => {
    stop();
    state.ai = data;
    state.html = data.html;
    window._aiWaiting = false;
    setBody(data.html, true);
    panel.innerHTML = aiReadyBanner(data);
    const cost = $('#aiCost');
    if (cost) cost.onclick = () => openUsageModal(data);
    const btn = $('#aiToggle');
    if (btn) btn.onclick = () => {
      const showAI = btn.dataset.mode !== 'enhanced';
      if (showAI) {
        setBody(state.html, true);
        btn.dataset.mode = 'enhanced';
        btn.textContent = 'Originale';
      } else {
        setBody(originalBody, false);
        btn.dataset.mode = 'original';
        btn.textContent = 'Testo AI';
      }
    };
    renderExports(a.id, true, pdfAvailable);
  };

  const showError = (e, msg) => {
    stop();
    state.ai = e || { status: 'error', error: msg || '' };
    window._aiWaiting = false;
    setBody(originalBody, false);
    panel.innerHTML = aiErrorBanner(msg || (e && e.error));
    const retry = $('#aiRetry');
    if (retry) retry.onclick = begin;
    renderExports(a.id, false, pdfAvailable);
  };

  const renderIdle = () => {
    const status = state.ai ? state.ai.status : 'idle';
    if (status === 'disabled') {
      panel.innerHTML = '';
      renderExports(a.id, false, pdfAvailable);
      return;
    }
    panel.innerHTML = aiIdleBanner(status === 'no_key', !!(state.ai && state.ai.images));
    const btn = $('#aiStart');
    if (btn) btn.onclick = begin;
    renderExports(a.id, false, pdfAvailable);
  };

  const poll = async () => {
    stop();
    if (!location.hash.startsWith(`#/articolo/${a.id}`)) return;
    try {
      const e = await jget(`/api/article/${a.id}/enhanced`);
      if (e.status === 'ready') { showReady(e); return; }
      if (e.status === 'error') { showError(e); return; }
      if (e.status === 'no_key' || e.status === 'disabled' || e.status === 'idle') {
        state.ai = e;
        window._aiWaiting = false;
        setBody(originalBody, false);
        renderIdle();
        return;
      }
      state.ai = e;
      setBody(aiPrepHtml(e), false);
      panel.innerHTML = '';
      const orig = $('#aiOriginal');
      if (orig) orig.onclick = () => openOriginalModal(a, originalBody);
      state.timer = setTimeout(poll, 2000);
      window._aiTimer = state.timer;
    } catch (_) {
      state.timer = setTimeout(poll, 5000);
      window._aiTimer = state.timer;
    }
  };

  const startFlow = () => {
    if (state.ai && state.ai.status === 'no_key') {
      openKeyModal(() => {
        state.ai = { status: 'idle' };
        openEstimateModal(a, { web: true, images: !!pdfAvailable }, handlers);
      });
      return;
    }
    openEstimateModal(a, { web: true, images: !!pdfAvailable }, handlers);
  };

  const handlers = {
    onStarted: snap => {
      state.ai = snap;
      window._aiWaiting = true;
      setBody(aiPrepHtml(snap), false);
      panel.innerHTML = '';
      const orig = $('#aiOriginal');
      if (orig) orig.onclick = () => openOriginalModal(a, originalBody);
      poll();
    },
    onShowReady: () => {
      jget(`/api/article/${a.id}/enhanced`).then(showReady).catch(() => poll());
    },
  };
  const begin = startFlow;

  if (state.ai && state.ai.status === 'ready') {
    showReady(state.ai);
  } else if (state.ai && aiBusyStatus(state.ai.status)) {
    window._aiWaiting = true;
    setBody(aiPrepHtml(state.ai), false);
    panel.innerHTML = '';
    const orig = $('#aiOriginal');
    if (orig) orig.onclick = () => openOriginalModal(a, originalBody);
    state.timer = setTimeout(poll, 1200);
    window._aiTimer = state.timer;
  } else {
    setBody(originalBody, false);
    renderIdle();
  }
}

async function articleView(id, params) {
  releaseExports();
  app.innerHTML = loading();
  try {
    const stats = await getStats();
    const pdfAvailable = !!stats.pdf_available;
    const q = params.get('q') || '';
    const mode = params.get('mode') || 'any';
    const prefix = params.get('prefix') === '1';
    const qp = new URLSearchParams();
    if (q) qp.set('q', q);
    if (mode !== 'any') qp.set('mode', mode);
    if (prefix) qp.set('prefix', '1');
    const a = await jget(`/api/article/${id}` + (qp.toString() ? '?' + qp : ''));
    const keep = qp.toString() ? '?' + qp.toString() : '';
    const hasBody = !!a.body_html;
    const showTabs = hasBody && pdfAvailable;

    // Il branch gratuito è il default: testo OCR normalizzato, PDF ed export.
    // La rilettura AI è un'azione esplicita, con stima e conferma.
    let enh = null;
    if (hasBody) {
      try { enh = await jget(`/api/article/${a.id}/enhanced`); } catch (_) { enh = null; }
    }
    const enhReady = !!(enh && enh.status === 'ready');
    const enhBusy = !!(enh && aiBusyStatus(enh.status));
    window._aiWaiting = enhBusy;
    const bodyMarkup = enhReady ? enh.html : (enhBusy ? aiPrepHtml(enh) : a.body_html);

    app.innerHTML = `
    <div class="read-progress" id="readProgress"><span></span></div>
    <section class="page"><div class="wrap">
      <div class="article-topline">
        <div class="breadcrumb">
          <a href="#/volumi">Tutti i volumi</a><span class="sep">/</span>
          <a href="#/anno/${a.year}">${a.year}</a><span class="sep">/</span>
          <a href="#/numero/${a.issue_id}">N° ${a.number}</a><span class="sep">/</span>
          <span>${esc(truncate(a.title, 60))}</span>
        </div>
        <div id="exportSlot"></div>
      </div>

      <header class="article-head">
        ${a.rubrica && a.rubrica !== 'Articoli' ? `<p class="eyebrow">${esc(a.rubrica)}</p>` : `<p class="eyebrow">${cap(a.month)} ${a.year} · N° ${a.number}</p>`}
        <h1>${esc(a.title)}</h1>
        <div class="byline"><b>di</b> ${authorLinks(a.authors)}</div>
        <div class="article-sub">Articolo ${a.position} di ${a.issue_total} · ${a.body_len ? num(a.body_len) + ' caratteri' : 'testo non disponibile'}</div>
        <div class="chips" style="margin-top:12px">${categoryLinks(a.categories)}</div>
      </header>

      <div class="article-grid">
        <div class="article-main">
          ${a.abstract ? `<div class="abstract-box"><span class="label">Abstract</span>${highlightText(a.abstract, parseTerms(q))}</div>` : ''}
          <div class="article-actions">
            <button class="btn" type="button" id="citeBtn">Cita</button>
            <a class="btn ghost" href="#/numero/${a.issue_id}">Vai al numero</a>
            ${!pdfAvailable ? `<span class="badge blue">Edizione solo testo · PDF non incluso</span>` : ''}
          </div>

          ${hasBody ? `
            <div class="reader-tools" id="readerTools">
              <span class="rt-label">Lettura</span>
              <button type="button" data-rt="minus" title="Testo più piccolo">A−</button>
              <button type="button" data-rt="plus" title="Testo più grande">A+</button>
              <button type="button" data-rt="theme" title="Cambia tema">Tema</button>
              <button type="button" data-rt="width" title="Cambia larghezza">Larghezza</button>
              <button type="button" data-rt="font" title="Cambia carattere">Carattere</button>
              <button type="button" data-rt="focus" title="Modalità lettura">Schermo intero</button>
            </div>
          ` : ''}

          ${showTabs ? `
            <div class="tabs" role="tablist">
              <button type="button" class="on" data-tab="text" role="tab">Testo</button>
              <button type="button" data-tab="pdf" role="tab">PDF originale</button>
            </div>` : ''}

          <div id="tabText" ${hasBody ? '' : 'hidden'}>
            ${hasBody ? `<div id="aiPanel"></div>
            <div class="ocr-note" id="ocrNote" ${enhReady ? 'hidden' : ''}><span>ⓘ</span><div><b>Testo OCR normalizzato.</b> Accenti, virgolette, spazi e paragrafi sono stati ripuliti
              automaticamente; restano possibili errori di riconoscimento. Il PDF originale resta la fonte autorevole.</div></div>
            <div class="body-text" id="bodyText">${bodyMarkup}</div>
            <div class="reader-end"><span>Fine dell'articolo</span></div>` : '<p class="muted">Testo non disponibile.</p>'}
          </div>

          <div id="tabPdf" ${hasBody ? 'hidden' : ''}>
            ${pdfAvailable ? `<div class="pdf-shell" id="pdfViewer">
              <div class="pdf-bar" role="toolbar" aria-label="Controlli del PDF">
                <div class="pdf-group">
                  <button type="button" data-pdf="prev" aria-label="Pagina precedente" title="Pagina precedente">←</button>
                  <span class="pdf-page">Pag. <input id="pdfPage" type="number" min="1" value="1" inputmode="numeric" aria-label="Numero di pagina"> / <span id="pdfTotal">–</span></span>
                  <button type="button" data-pdf="next" aria-label="Pagina successiva" title="Pagina successiva">→</button>
                </div>
                <div class="pdf-group">
                  <button type="button" data-pdf="zoomout" aria-label="Riduci lo zoom" title="Riduci">−</button>
                  <span class="pdf-zoom" id="pdfZoom">100%</span>
                  <button type="button" data-pdf="zoomin" aria-label="Aumenta lo zoom" title="Aumenta">+</button>
                  <button type="button" data-pdf="fit" title="Adatta alla larghezza">Adatta</button>
                </div>
                <div class="pdf-group pdf-links" ${window.__LESCIENZE_NATIVE__ ? 'hidden' : ''}>
                  <a href="/pdf/${a.id}" target="_blank" rel="noopener">Apri originale</a>
                  <a href="/pdf/${a.id}?download=1" data-export="pdf" data-filename="${a.file || 'documento.pdf'}">Scarica</a>
                </div>
              </div>
              <div class="pdf-stage" id="pdfStage" tabindex="0" aria-label="PDF: ${esc(a.title)}">
                <div class="pdf-loading"><div class="spinner"></div>Caricamento PDF…</div>
              </div>
            </div>` : `<div class="no-results" style="padding:40px"><h3>PDF non disponibile</h3>
              <p>Questa è la versione portabile solo testo: i PDF originali non sono inclusi.</p></div>`}
          </div>

          <nav class="prevnext">
            ${a.prev ? `<a href="#/articolo/${a.prev.id}${keep}"><span>Articolo precedente · ←</span>${esc(a.prev.title)}</a>` : '<span></span>'}
            ${a.next ? `<a class="next" href="#/articolo/${a.next.id}${keep}"><span>Articolo successivo · →</span>${esc(a.next.title)}</a>` : ''}
          </nav>
        </div>

        <aside>
          <div class="sidecard">
            ${a.issue_cover ? `<div class="cover"><a href="#/numero/${a.issue_id}"><img src="${a.issue_cover}" alt=""></a></div>` : ''}
            <a class="issue-link" href="#/numero/${a.issue_id}">${cap(a.month)} ${a.year}</a>
            <div class="issue-sub">Numero ${a.number}</div>
          </div>
          <div class="sidecard">
            <h4>Scheda</h4>
            <div class="kv"><span>Rubrica</span><span>${esc(a.rubrica || '—')}</span></div>
            <div class="kv"><span>Anno</span><span>${a.year}</span></div>
            <div class="kv"><span>Numero</span><span>${a.number}</span></div>
            <div class="kv"><span>Posizione</span><span>${a.position} / ${a.issue_total}</span></div>
            ${pdfAvailable ? `<div class="kv"><span>DVD</span><span>${a.iso}</span></div>
            <div class="kv"><span>File</span><span>${esc(a.file)}</span></div>
            <div class="kv"><span>Dimensione</span><span>${fmtSize(a.size)}</span></div>` : ''}
            <div class="kv"><span>Testo</span><span>${a.body_len ? num(a.body_len) + ' caratteri' : 'non disponibile'}</span></div>
          </div>
          <div class="sidecard">
            <h4>Autori</h4>
            <div style="display:flex;flex-wrap:wrap;gap:5px">${a.authors.length ? a.authors.map(x => `<a class="chip" href="#/autore/${x.id}">${esc(x.name)}</a>`).join('') : '<span class="faint small">Non indicati</span>'}</div>
          </div>
          ${hasBody ? `<div class="sidecard reading-note"><h4>Come leggere</h4>
            <p class="small muted" style="margin:0">Usa <b>←</b> e <b>→</b> per passare da un articolo all'altro.
            <b>Esc</b> esce dalla modalità lettura. Le preferenze di lettura restano memorizzate.</p></div>` : ''}
        </aside>
      </div>
    </div></section>`;

    setupEnhancement(a, a.body_html, enh, pdfAvailable);

    /* --- tab PDF/testo --- */
    let pdfLoaded = false;
    let pdfLoading = false;
    $$('[data-tab]').forEach(btn => btn.addEventListener('click', () => {
      const tab = btn.dataset.tab;
      // Durante la rigenerazione il PDF non deve sostituire il viewer:
      // si apre in una finestra separata e il progresso resta visibile.
      if (tab === 'pdf' && window._aiWaiting) {
        aiOpenPDF(a.id);
        return;
      }
      $$('[data-tab]').forEach(b => b.classList.toggle('on', b === btn));
      $('#tabText').hidden = tab !== 'text';
      $('#tabPdf').hidden = tab !== 'pdf';
      if (tab === 'pdf' && !pdfLoaded && !pdfLoading && pdfAvailable) {
        pdfLoading = true;
        mountPDF($('#pdfViewer'), a.id, a.title)
          .then(() => { pdfLoaded = true; })
          .finally(() => { pdfLoading = false; });
      }
    }));

    // Without OCR text there is no tab bar: the PDF is the only reading mode,
    // so open it immediately instead of leaving the loading placeholder.
    if (!hasBody && pdfAvailable) {
      const viewer = $('#pdfViewer');
      if (viewer) {
        pdfLoading = true;
        mountPDF(viewer, a.id, a.title)
          .then(() => { pdfLoaded = true; })
          .finally(() => { pdfLoading = false; });
      }
    }

    /* --- preferenze di lettura --- */
    const bodyText = $('#bodyText');
    if (bodyText) {
      const KEY = 'ls-reader-prefs';
      const defaults = { size: 18.5, width: 70, font: 'serif', theme: 'paper' };
      let prefs = { ...defaults };
      try { prefs = { ...defaults, ...(JSON.parse(localStorage.getItem(KEY) || '{}')) }; } catch (_) {}
      const apply = () => {
        bodyText.style.fontSize = prefs.size + 'px';
        bodyText.style.maxWidth = prefs.width + 'ch';
        bodyText.style.fontFamily = prefs.font === 'sans' ? 'var(--sans)' : 'var(--serif)';
        bodyText.dataset.theme = prefs.theme;
        localStorage.setItem(KEY, JSON.stringify(prefs));
      };
      apply();
      const tools = $('#readerTools');
      tools.addEventListener('click', e => {
        const b = e.target.closest('[data-rt]'); if (!b) return;
        const cmd = b.dataset.rt;
        if (cmd === 'minus') prefs.size = Math.max(15, prefs.size - 1);
        if (cmd === 'plus') prefs.size = Math.min(26, prefs.size + 1);
        if (cmd === 'theme') prefs.theme = { paper: 'sepia', sepia: 'dark', dark: 'paper' }[prefs.theme] || 'paper';
        if (cmd === 'width') prefs.width = { 62: 70, 70: 80, 80: 62 }[prefs.width] || 70;
        if (cmd === 'font') prefs.font = prefs.font === 'serif' ? 'sans' : 'serif';
        if (cmd === 'focus') {
          document.body.classList.toggle('focus-mode');
          b.textContent = document.body.classList.contains('focus-mode') ? 'Esci' : 'Schermo intero';
          return;
        }
        apply();
      });

      /* progresso di lettura */
      const prog = $('#readProgress span');
      const onScroll = () => {
        const h = document.documentElement;
        const max = h.scrollHeight - h.clientHeight;
        prog.style.width = (max > 0 ? Math.min(100, (h.scrollTop / max) * 100) : 0) + '%';
      };
      window.addEventListener('scroll', onScroll, { passive: true });
      onScroll();
      window._articleCleanup = () => window.removeEventListener('scroll', onScroll);
    }

    /* --- tastiera --- */
    if (window._articleKeyHandler) document.removeEventListener('keydown', window._articleKeyHandler);
    window._articleKeyHandler = e => {
      if (e.key === 'Escape' && document.body.classList.contains('focus-mode')) {
        document.body.classList.remove('focus-mode');
        const b = document.querySelector('[data-rt="focus"]'); if (b) b.textContent = 'Schermo intero';
      }
      // When the PDF tab is open, arrows belong to the document viewer.
      const pdfTab = document.getElementById('tabPdf');
      if (pdfTab && !pdfTab.hidden) return;
      if (/^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName)) return;
      const target = e.key === 'ArrowLeft' ? a.prev : e.key === 'ArrowRight' ? a.next : null;
      if (target && !e.altKey && !e.ctrlKey && !e.metaKey) {
        e.preventDefault();
        navigate(`#/articolo/${target.id}${keep}`);
      }
    };
    document.addEventListener('keydown', window._articleKeyHandler);

    /* --- citazione --- */
    $('#citeBtn').addEventListener('click', async () => {
      const authors = a.authors.map(x => x.name).join(', ');
      const cite = `${authors}, «${a.title}», Le Scienze, n. ${a.number}, ${cap(a.month).toLowerCase()} ${a.year}.`;
      try {
        await navigator.clipboard.writeText(cite);
        toast('Citazione copiata negli appunti');
      } catch (_) {
        toast('Copia non disponibile: ' + cite);
      }
    });
  } catch (err) { app.innerHTML = errorBox(err); }
}

/* ---------- visualizzatore PDF ------------------------------------------- */
let pdfLibPromise = null;

function loadPDFLib() {
  if (!pdfLibPromise) {
    pdfLibPromise = import('/pdfjs/pdf.min.mjs').then(lib => {
      lib.GlobalWorkerOptions.workerSrc = '/pdfjs/pdf.worker.min.mjs';
      return lib;
    }).catch(err => {
      pdfLibPromise = null;
      throw err;
    });
  }
  return pdfLibPromise;
}

// mountPDF renders one page at a time with PDF.js. It is intentionally
// lightweight: the full PDF.js viewer would add a second UI, while here we
// need only page navigation, zoom and fit-to-width.
async function mountPDF(root, id, title) {
  if (!root) return;
  if (window._pdfCleanup) { window._pdfCleanup(); window._pdfCleanup = null; }
  if (window._aiStop) { window._aiStop(); window._aiStop = null; }
  if (typeof closeAiModal === 'function') closeAiModal();
  if (typeof releaseExports === 'function') releaseExports();

  const stage = root.querySelector('#pdfStage');
  const bar = root.querySelector('.pdf-bar');
  const pageInput = root.querySelector('#pdfPage');
  const totalEl = root.querySelector('#pdfTotal');
  const zoomEl = root.querySelector('#pdfZoom');
  const src = `/pdf/${id}`;

  let doc = null, page = 1, zoom = 1, task = null, dead = false, observer = null;

  const cleanup = () => {
    dead = true;
    if (observer) observer.disconnect();
    if (task) { try { task.cancel(); } catch (_) {} }
    if (doc) { try { doc.destroy(); } catch (_) {} }
    if (window._pdfCleanup === cleanup) window._pdfCleanup = null;
  };
  window._pdfCleanup = cleanup;

  const native = !!window.__LESCIENZE_NATIVE__;
  const fail = err => {
    console.error('PDF', err);
    const msg = err && err.message ? err.message : 'Errore sconosciuto';
    stage.innerHTML = `<div class="pdf-error"><h3>Impossibile aprire il PDF</h3>
      <p>${esc(msg)}</p>
      ${native
        ? `<p class="small muted">Il testo dell’articolo resta disponibile anche senza connessione.</p>`
        : `<p><a class="btn" href="${src}" target="_blank" rel="noopener">Apri in una nuova scheda</a>
        <a class="btn" href="${src}?download=1">Scarica</a></p>`}</div>`;
  };

  const setZoom = z => {
    zoom = Math.min(3, Math.max(0.5, z));
    renderPage(page);
  };

  async function renderPage(n, scroll) {
    if (!doc || dead) return;
    n = Math.min(Math.max(1, Math.round(n)), doc.numPages);
    page = n;
    pageInput.value = n;
    let p;
    try { p = await doc.getPage(n); } catch (err) { if (!dead) fail(err); return; }
    if (dead) return;

    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    const base = p.getViewport({ scale: 1 });
    const avail = Math.max(240, (root.clientWidth || stage.clientWidth) - 28);
    const scale = (avail / base.width) * zoom;
    const viewport = p.getViewport({ scale: scale * dpr });

    let canvas = stage.querySelector('canvas');
    if (!canvas) {
      stage.replaceChildren();
      canvas = document.createElement('canvas');
      canvas.className = 'pdf-canvas';
      stage.appendChild(canvas);
    }
    canvas.width = Math.floor(viewport.width);
    canvas.height = Math.floor(viewport.height);
    canvas.style.width = Math.floor(viewport.width / dpr) + 'px';
    canvas.style.height = Math.floor(viewport.height / dpr) + 'px';

    const ctx = canvas.getContext('2d', { alpha: false });
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);

    if (task) { try { task.cancel(); } catch (_) {} }
    const t = p.render({ canvasContext: ctx, viewport });
    task = t;
    try {
      await t.promise;
    } catch (err) {
      if (!err || err.name !== 'RenderingCancelledException') { fail(err); return; }
    }
    if (task === t) task = null;

    bar.querySelector('[data-pdf="prev"]').disabled = n <= 1;
    bar.querySelector('[data-pdf="next"]').disabled = n >= doc.numPages;
    zoomEl.textContent = Math.round(zoom * 100) + '%';
    if (scroll) stage.scrollTop = 0;
  }

  bar.addEventListener('click', e => {
    const b = e.target.closest('[data-pdf]');
    if (!b || !doc) return;
    switch (b.dataset.pdf) {
      case 'prev': renderPage(page - 1, true); break;
      case 'next': renderPage(page + 1, true); break;
      case 'zoomin': setZoom(zoom * 1.25); break;
      case 'zoomout': setZoom(zoom / 1.25); break;
      case 'fit': setZoom(1); break;
    }
  });
  pageInput.addEventListener('change', () => renderPage(Number(pageInput.value) || 1, true));
  pageInput.addEventListener('keydown', e => {
    if (e.key === 'Enter') { e.preventDefault(); renderPage(Number(pageInput.value) || 1, true); }
  });
  stage.addEventListener('pointerdown', () => stage.focus({ preventScroll: true }));
  stage.addEventListener('keydown', e => {
    if (!doc) return;
    const cmds = {
      ArrowLeft: () => renderPage(page - 1, true),
      PageUp: () => renderPage(page - 1, true),
      ArrowRight: () => renderPage(page + 1, true),
      PageDown: () => renderPage(page + 1, true),
      '+': () => setZoom(zoom * 1.25),
      '=': () => setZoom(zoom * 1.25),
      '-': () => setZoom(zoom / 1.25),
      '0': () => setZoom(1),
    };
    const cmd = cmds[e.key];
    if (cmd) { e.preventDefault(); e.stopPropagation(); cmd(); }
  });

  try {
    const lib = await loadPDFLib();
    // Nell'app Android il PDF arriva dal server tramite il plugin nativo
    // (Basic Auth inclusa) e viene passato a PDF.js come byte: niente
    // richieste cross-origin né mixed content.
    let source = { url: src };
    if (window.__nativePdfSource) source = await window.__nativePdfSource(id);
    doc = await lib.getDocument(source).promise;
    if (dead) { try { doc.destroy(); } catch (_) {} return; }
    totalEl.textContent = doc.numPages;
    pageInput.max = doc.numPages;
    await renderPage(1);
    if (!dead && typeof ResizeObserver === 'function') {
      observer = new ResizeObserver(debounce(() => { if (!dead) renderPage(page); }, 180));
      observer.observe(stage);
    }
  } catch (err) {
    if (!dead) fail(err);
  }
}

function parseTerms(q) {
  if (!q) return [];
  const out = [];
  q.replace(/"([^"]+)"/g, (_, p) => { out.push(p); return ' '; })
    .split(/[^\p{L}\p{N}]+/u).forEach(w => { if (w) out.push(w); });
  return [...new Set(out)].filter(Boolean);
}

/* ---------- autori / categorie ------------------------------------------ */
async function authorsView(params) {
  app.innerHTML = loading();
  try {
    const authors = await getAuthors();
    const state = { q: '', letter: '' };
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="page-head">
        <p class="eyebrow">Indice degli autori</p>
        <h1>Le firme</h1>
        <p class="lede">${num(authors.length)} autori e autrici. Cerca per nome o cognome, oppure
          sfoglia per iniziale.</p>
      </div>
      <div class="searchbox" style="max-width:520px;margin:0 0 24px">
        <div class="field">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>
          <input type="search" id="authorSearch" placeholder="Cerca un autore…" aria-label="Cerca un autore">
        </div>
      </div>
      <div class="alpha" id="alpha"></div>
      <div id="peopleWrap"></div>
    </div></section>`;

    const letters = ['', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'];
    const alpha = $('#alpha');
    const wrap = $('#peopleWrap');

    function render() {
      const f = normalize(state.q);
      let list = authors;
      if (state.letter) list = list.filter(a => normalize(a.sort).startsWith(state.letter.toLowerCase()));
      if (f) list = list.filter(a => normalize(a.name).includes(f));
      const shown = list.slice(0, 400);
      wrap.innerHTML = `
        <div class="results-count" style="margin-bottom:12px">${num(list.length)} autori${state.q || state.letter ? ' trovati' : ''}</div>
        <div class="people-grid">
          ${shown.map(a => `<a href="#/autore/${a.id}"><span>${esc(a.name)}</span><span class="n">${a.n}</span></a>`).join('')}
        </div>
        ${list.length > shown.length ? `<p class="muted small" style="margin-top:14px">Mostrati i primi ${shown.length}; affina la ricerca per vedere gli altri.</p>` : ''}`;
      alpha.innerHTML = letters.map(l => `<button type="button" data-letter="${l}" class="${state.letter === l ? 'on' : ''}">${l || 'Tutti'}</button>`).join('');
    }

    alpha.addEventListener('click', e => {
      const b = e.target.closest('[data-letter]'); if (!b) return;
      state.letter = b.dataset.letter;
      render();
    });
    $('#authorSearch').addEventListener('input', debounce(e => { state.q = e.target.value; render(); }, 160));
    render();
  } catch (err) { app.innerHTML = errorBox(err); }
}

async function categoriesView() {
  app.innerHTML = loading();
  try {
    const cats = await getCategories();
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="page-head">
        <p class="eyebrow">Indice delle categorie</p>
        <h1>Gli ambiti disciplinari</h1>
        <p class="lede">${cats.length} categorie tematiche. Ogni articolo può appartenere a più ambiti.</p>
      </div>
      <div class="cat-grid">
        ${cats.map(c => `<a class="cat-card" href="#/categoria/${c.id}">
          <strong>${esc(c.name)}</strong><span>${num(c.n)} articoli</span></a>`).join('')}
      </div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

async function authorView(id) {
  app.innerHTML = loading();
  try {
    const a = await jget('/api/author/' + id);
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="breadcrumb"><a href="#/autori">Autori</a><span class="sep">/</span><span>${esc(a.name)}</span></div>
      <div class="page-head">
        <p class="eyebrow">Autore</p>
        <h1>${esc(a.name)}</h1>
        <p class="lede">${num(a.n)} ${a.n === 1 ? 'articolo' : 'articoli'} nell'archivio.</p>
      </div>
      <div class="artlist">
        ${a.articles.map(x => articleRow(x)).join('') || '<p class="muted">Nessun articolo.</p>'}
      </div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

async function categoryView(id) {
  app.innerHTML = loading();
  try {
    const c = await jget('/api/category/' + id);
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="breadcrumb"><a href="#/categorie">Categorie</a><span class="sep">/</span><span>${esc(c.name)}</span></div>
      <div class="page-head">
        <p class="eyebrow">Categoria</p>
        <h1>${esc(c.name)}</h1>
        <p class="lede">${num(c.n)} ${c.n === 1 ? 'articolo' : 'articoli'} in questo ambito.</p>
      </div>
      <div class="artlist">
        ${c.articles.map(x => articleRow(x)).join('') || '<p class="muted">Nessun articolo.</p>'}
      </div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

function articleRow(a) {
  return `<article class="artrow">
    <div class="idx">${a.year}</div>
    <div>
      <h3><a href="#/articolo/${a.id}">${esc(a.title)}</a></h3>
      <div class="small muted">${authorLinks(a.authors)}</div>
      <div class="small" style="margin-top:3px">${a.categories.map(c => `<a href="#/categoria/${c.id}">${esc(c.name)}</a>`).join(' · ')}</div>
      ${a.abstract ? `<p class="abs">${esc(truncate(a.abstract, 230))}</p>` : ''}
    </div>
    <div class="side"><b>${fmtIssue(a)}</b><br><span class="badge">DVD ${a.iso}</span></div>
  </article>`;
}

/* ---------- info --------------------------------------------------------- */
async function infoView() {
  app.innerHTML = loading();
  try {
    const s = await getStats();
    app.innerHTML = `
    <section class="page"><div class="wrap">
      <div class="page-head">
        <p class="eyebrow">Il progetto</p>
        <h1>Un archivio, di nuovo leggibile</h1>
        <p class="lede">Come è nato questo clone e che cosa c'è dentro.</p>
      </div>
      <div class="statgrid">
        <div><strong>${num(s.issues)}</strong><span>numeri</span></div>
        <div><strong>${num(s.articles)}</strong><span>articoli</span></div>
        <div><strong>${num(s.authors)}</strong><span>autori</span></div>
        <div><strong>${num(s.with_text)}</strong><span>testi OCR</span></div>
      </div>
      <div class="prose">
        <p>Il DVD originale de <i>Le Scienze — 500 Numeri</i> conteneva un'applicazione Flash
          avvolta in un runtime Windows/Mac (Zinc/MDM) con un database SQLite e i PDF degli articoli
          divisi su due dischi a doppio strato. L'installer non funziona più sui sistemi moderni,
          ma i dati sono rimasti perfettamente leggibili.</p>

        <h2>Che cosa è stato ricostruito</h2>
        <ul>
          <li><b>Il catalogo</b> — 501 numeri, 4.576 articoli, ${num(s.authors)} autori, 51 categorie, 6 rubriche,
            con titoli, abstract e legami autore/categoria.</li>
          <li><b>La ricerca full-text</b> — il testo OCR di ${num(s.with_text)} articoli è stato
            indicizzato con SQLite FTS5: si può cercare per parola, tutte le parole, frase esatta,
            prefisso, e combinare filtri per anno, categoria, autore e rubrica.</li>
          <li><b>I PDF</b> — vengono letti direttamente da un'unica immagine ISO, senza estrarli
            e senza duplicarli: il server apre il file dentro l'immagine e ne invia solo le parti
            richieste dal lettore. In alternativa si può indicare una cartella già estratta.</li>
          <li><b>Le copertine</b> — le 501 copertine storiche, recuperate dall'installer.</li>
        </ul>
        <p>Esistono due edizioni dello stesso archivio: <b>solo testo</b>, con catalogo, ricerca e
          testi OCR ma senza PDF, e <b>testo + PDF</b>, con l'immagine ISO accanto al programma.
          L'interfaccia si adatta da sola e mostra i comandi PDF solo quando sono disponibili.</p>

        <h2>La ricerca, in pratica</h2>
        <p>La sintassi è volutamente semplice: si scrive una o più parole e si sceglie una modalità.
          <b>Almeno una parola</b> è la ricerca OR; <b>Tutte le parole</b> è la AND; <b>Frase esatta</b>
          cerca la sequenza precisa. <b>Ricerca approssimativa</b> trasforma ogni parola in un prefisso
          (<code>neuro*</code> trova neuroscienze, neuroni, neuroprotesi…). <b>Cerca nel testo completo</b>
          estende la ricerca dal titolo/abstract al corpo dell'articolo.</p>
        <p>La ricerca è insensibile ad accenti e maiuscole: <code>perche</code> trova anche
          «perché» e «perche'», <code>citta</code> trova «città». I risultati sono ordinati per
          rilevanza (BM25) oppure cronologicamente.</p>

        <div class="callout">
          <b>Nota sull'OCR.</b> I testi sono quelli prodotti nel 2008-2010 con OmniPage.
          Contengono errori tipici dell'epoca: «11» per «Il», virgolette rese con «y»,
          parole incollate. Non sono stati corretti automaticamente per non alterare
          il contenuto: il PDF originale resta la fonte di riferimento.
        </div>

        <h2>Per chi vuole metterci le mani</h2>
        <p>Il progetto è composto da tre pezzi indipendenti:</p>
        <ul>
          <li><b>Il server</b> — un unico binario Go statico, senza dipendenze esterne:
            API JSON, ricerca FTS5, streaming dei PDF dall'ISO o da cartella, Basic Auth
            opzionale, log e arresto pulito.</li>
          <li><b>Il database</b> — SQLite con indice FTS5, costruito una volta a partire dai
            dati dell'installer originale. Contiene ${num(s.articles)} articoli e
            ${num(s.with_text)} testi OCR.</li>
          <li><b>L'interfaccia</b> — HTML, CSS e JavaScript senza framework, incorporata nel
            binario e servita dallo stesso server. È anche una PWA installabile sulla schermata
            Home; su iPhone/iPad richiede HTTPS e funziona online-first.</li>
        </ul>
        <p>L'avvio tipico è:</p>
        <p><code>./lescienze --db data/library.db --iso archivio.iso</code></p>
        <p>Al posto dell'ISO si può usare <code>--pdf-dir cartella/</code>; senza nessuno dei due
          il programma parte in modalità solo testo. Con <code>--user</code> e <code>--pass</code>
          si protegge l'accesso, utile quando il server è raggiungibile dalla rete di casa.</p>

        <h2>Una nota sui due DVD</h2>
        <p>Contrariamente a quanto si potrebbe pensare, il DVD 1 non conteneva «la prima metà»
          dell'archivio: conteneva tutti gli articoli dal 1975 al 2010 più la rubrica matematica
          dal 1968, mentre il DVD 2 conteneva gli articoli «normali» dal 1968 al 1974. I due dischi
          sono stati riuniti in un'unica immagine, così il server non chiede mai di cambiare disco.</p>
      </div>
    </div></section>`;
  } catch (err) { app.innerHTML = errorBox(err); }
}

/* ---------- impostazioni AI --------------------------------------------- */
async function aiView() {
  app.innerHTML = loading('Stato delle funzioni AI…');
  let st;
  try { st = await jget('/api/ai/status?verify=1'); } catch (e) { app.innerHTML = errorBox(e); return; }

  const ready = !!st.ai_ready;
  const configured = !!st.ai_configured;
  let creditLine = '';
  const c = st.credits;
  if (c) {
    if (c.limit != null && c.limit > 0) {
      creditLine = `Credito OpenRouter: usato ${aiUSD(c.usage || 0)} di ${aiUSD(c.limit)}` +
        (c.remaining != null ? ` · restano ${aiUSD(c.remaining)}` : '');
    } else {
      creditLine = `Credito OpenRouter usato: ${aiUSD(c.usage || 0)}` + (c.is_free_tier ? ' · piano gratuito' : '');
    }
  } else if (st.credits_error) {
    creditLine = 'Credito non leggibile: ' + st.credits_error;
  }

  const stateText = ready ? 'La chiave è configurata: puoi avviare una rilettura da qualsiasi articolo.'
    : configured ? 'Manca la chiave: inseriscila qui sotto per abilitare la rilettura.'
    : 'Il server non ha un modello AI configurato.';
  const imagesText = st.images
    ? 'Le figure originali vengono rigenerate dal PDF (massimo 3 per articolo).'
    : 'Solo testo: su questo server le figure non vengono rigenerate.';

  app.innerHTML = `<section class="page"><div class="wrap"><div class="ai-page">
    <div class="breadcrumb"><a href="#/">Home</a><span class="sep">/</span><span>AI</span></div>
    <h1>Rilettura AI</h1>
    <p class="lede">La rilettura AI è un servizio a pagamento e resta spenta finché non la avvii da un articolo. Prima di ogni elaborazione vedi la stima dei costi e i modelli impiegati; a fine lavorazione puoi vedere il costo effettivo riportato da OpenRouter.</p>

    <div class="ai-settings">
      <div class="ai-setting-head">
        <span class="ai-dot ${ready ? 'on' : ''}"></span>
        <div><b>${ready ? 'Pronta' : 'Non pronta'}</b><p class="small muted">${stateText}</p></div>
      </div>
      ${st.masked ? `<div class="kv"><span>Chiave</span><span><code>${esc(st.masked)}</code> · ${st.source === 'env' ? 'variabile d’ambiente' : 'file sul server'}</span></div>` : ''}
      ${creditLine ? `<p class="small muted" style="margin:10px 0 0">${esc(creditLine)}</p>` : ''}
      ${st.editable ? `
        <label class="field-label" for="aiPageKey">${st.configured ? 'Sostituisci la chiave' : 'Inserisci la chiave OpenRouter'}</label>
        <div class="key-row">
          <input id="aiPageKey" type="password" autocomplete="off" spellcheck="false" placeholder="sk-or-v1-…">
          <button class="btn primary" type="button" id="aiPageSave">Verifica e salva</button>
        </div>
        <p class="small muted">La chiave viene salvata in <code>${esc(st.path || 'llm.key')}</code>, leggibile solo dal servizio, e non viene mai mostrata né registrata nei log.</p>
        <div class="ai-form-error" id="aiPageErr" hidden></div>
        ${st.configured ? '<p style="margin-top:14px"><button class="btn ghost sm" type="button" id="aiPageRemove">Rimuovi la chiave</button></p>' : ''}
      ` : '<p class="small muted">La chiave è gestita dall’amministratore tramite variabile d’ambiente e non è modificabile da qui.</p>'}
    </div>

    <div class="ai-settings">
      <h2 style="font-size:18px;margin:0 0 10px">Modelli e servizi</h2>
      <div class="kv"><span>Testo / vision</span><span>${esc(st.text_model || '—')}</span></div>
      <div class="kv"><span>Editoriale</span><span>${esc(st.editor_model || '—')}</span></div>
      <div class="kv"><span>Immagini</span><span>${esc(st.image_model || '—')}</span></div>
      <div class="kv"><span>Ricerca web</span><span>${st.web ? 'attiva' : 'disattivata'}</span></div>
      <div class="kv"><span>Figure</span><span>${st.images ? 'attive (max 3)' : 'disattivate'}</span></div>
      <p class="small muted" style="margin:12px 0 0">${imagesText}</p>
    </div>

    <div class="ai-settings">
      <h2 style="font-size:18px;margin:0 0 8px">Altri articoli già tradotti</h2>
      <p class="small muted" style="margin:0 0 12px">Risultati già presenti su questo server: si aprono senza rilanciare la pipeline e senza costi.</p>
      <div id="aiHistory"><p class="small muted" style="margin:0">Caricamento…</p></div>
    </div>

    <div class="ai-settings">
      <h2 style="font-size:18px;margin:0 0 8px">Privacy</h2>
      <p class="small muted" style="margin:0">Quando avvii una rilettura, il testo dell’articolo (e, nell’edizione completa, le pagine del PDF necessarie alle figure) lascia la LAN e viene inviato a OpenRouter e al provider del modello. Nient’altro viene inviato: niente cronologia di lettura, niente ricerche, niente altri articoli. La chiave resta sul server.</p>
    </div>
  </div></div></section>`;

  aiHistoryLoad();

  const save = $('#aiPageSave');
  if (save) {
    const input = $('#aiPageKey');
    const err = $('#aiPageErr');
    save.onclick = async () => {
      const key = input.value.trim();
      if (!key) { fieldError(err, 'Incolla la chiave OpenRouter.'); return; }
      save.disabled = true;
      save.textContent = 'Verifica…';
      fieldError(err, '');
      try {
        const r = await jpost('/api/ai/key', { key });
        toast(r.warning || 'Chiave salvata');
        aiView();
      } catch (e) {
        fieldError(err, e.message);
        save.disabled = false;
        save.textContent = 'Verifica e salva';
      }
    };
  }
  const rem = $('#aiPageRemove');
  if (rem) rem.onclick = async () => {
    if (!confirm('Rimuovere la chiave OpenRouter dal server? La rilettura AI smetterà di funzionare.')) return;
    try { await jdel('/api/ai/key'); toast('Chiave rimossa'); aiView(); }
    catch (e) { toast('Rimozione non riuscita: ' + e.message); }
  };
}

/* ---------- router ------------------------------------------------------- */
async function router() {
  closeAiModal();
  // Nell'app nativa l'avvio attende il controllo del database locale: senza
  // archivio si mostra la schermata di primo avvio.
  if (window.__archiveGate) {
    await window.__archiveGate;
    if (window.__archiveSetup) return;
  }
  if (window._articleCleanup) { window._articleCleanup(); window._articleCleanup = null; }
  if (window._pdfCleanup) { window._pdfCleanup(); window._pdfCleanup = null; }
  if (window._articleKeyHandler) {
    document.removeEventListener('keydown', window._articleKeyHandler);
    window._articleKeyHandler = null;
  }
  document.body.classList.remove('focus-mode');
  const raw = (location.hash || '#/').slice(1);
  const [path, query] = raw.split('?');
  const params = new URLSearchParams(query || '');
  const segs = path.split('/').filter(Boolean);
  window.scrollTo(0, 0);
  mainnav.classList.remove('open');
  menuBtn.setAttribute('aria-expanded', 'false');

  if (segs.length === 0) return homeView();
  switch (segs[0]) {
    case 'cerca': return searchView(params);
    case 'volumi': return volumesView();
    case 'anno': return yearView(Number(segs[1]));
    case 'numero': return issueView(Number(segs[1]));
    case 'articolo': return articleView(Number(segs[1]), params);
    case 'autori': return authorsView(params);
    case 'autore': return authorView(Number(segs[1]));
    case 'categorie': return categoriesView();
    case 'categoria': return categoryView(Number(segs[1]));
    case 'info': return infoView();
    case 'ai': return aiView();
    default: return homeView();
  }
}

window.addEventListener('hashchange', router);
router();

/* ---------- PWA ---------------------------------------------------------- */
if ('serviceWorker' in navigator && window.isSecureContext && !window.__LESCIENZE_NATIVE__) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js', { scope: '/' }).catch(err => {
      // Senza HTTPS (o su localhost) il browser rifiuta il registro: l'app
      // continua a funzionare online come sito normale.
      console.warn('Service worker non registrato:', err && err.message);
    });
  });
}

document.addEventListener('click', e => {
  const a = e.target.closest('a[data-export]');
  if (a) {
    e.preventDefault();
    const key = a.dataset.export;
    downloadExport(key, a.href, a.dataset.filename || 'Le-Scienze-articolo.' + (key === 'pdf' ? 'pdf' : key));
    const det = a.closest('details'); if (det) det.open = false;
    return;
  }
  if (!e.target.closest('.export-menu')) {
    document.querySelectorAll('.export-menu[open]').forEach(d => { d.open = false; });
  }
});

window.addEventListener('offline', () => toast(document.documentElement.classList.contains('ios')
  ? 'Sei offline: su iPhone e iPad serve la connessione al server.'
  : "Sei offline: i dati dell'archivio non sono raggiungibili."));
window.addEventListener('online', () => toast('Connessione ripristinata.'));

/* ---------- avviso HTTP --------------------------------------------------- */
if (location.protocol === 'http:' && !window.__LESCIENZE_NATIVE__) {
  const bar = document.createElement('div');
  bar.className = 'http-warn';
  bar.innerHTML = '<span>Modalità HTTP: Chrome chiede conferma a ogni download.</span> ' +
    '<a href="?https=1' + (location.hash || '') + '">Passa a HTTPS</a>';
  document.body.prepend(bar);
}

