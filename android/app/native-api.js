/* Le Scienze — API locale per l'app Android.
 *
 * L'interfaccia web parla con il server Go attraverso pochi endpoint JSON.
 * Nell'app offline gli stessi percorsi vengono risolti qui, eseguendo le
 * stesse query SQL sul database scaricato e restituendo la stessa forma
 * JSON. L'adattatore SQL arriva dal plugin nativo (o da node:sqlite nei
 * test di parità), quindi questo file non conosce Android.
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === 'object' && module.exports) {
    module.exports = api;
  } else {
    root.NativeArchive = api;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  'use strict';

  const MAX_PER_PAGE = 500;
  const SNIPPET_TOKENS = 42;
  const FT_WEIGHTS = '8.0, 4.0, 3.0, 2.0, 1.0';
  const QUOTED_RE = /"([^"]+)"/g;
  const WORD_RE = /[\p{L}\p{N}\p{M}]+/gu;

  function escapeHTML(s) {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  }

  function renderMarked(text) {
    return escapeHTML(text).replace(/\x01/g, '<mark>').replace(/\x02/g, '</mark>');
  }

  function paragraphsHTML(text) {
    let out = '';
    for (const p of text.split('\n\n')) {
      if (!p.trim()) continue;
      out += '<p>' + renderMarked(p) + '</p>';
    }
    return out;
  }

  function buildMatch(q, mode, prefix) {
    q = (q || '').trim();
    if (!q) return { match: '', terms: [] };

    const phrases = [];
    for (const m of q.matchAll(QUOTED_RE)) {
      const p = m[1].trim();
      if (p) phrases.push(p);
    }
    const rest = q.replace(QUOTED_RE, ' ');
    const words = rest.match(WORD_RE) || [];
    const quoted = s => '"' + s.replace(/"/g, '""') + '"';

    const parts = phrases.map(quoted);
    if (mode === 'phrase') {
      if (words.length) parts.push(quoted(words.join(' ')));
    } else if (words.length) {
      const op = mode === 'all' ? ' AND ' : ' OR ';
      parts.push('(' + words.map(w => (prefix ? w + '*' : quoted(w))).join(op) + ')');
    }
    if (!parts.length) return { match: '', terms: [] };
    return { match: parts.join(' AND '), terms: parseTerms(q) };
  }

  function parseTerms(q) {
    const terms = [];
    for (const m of q.matchAll(QUOTED_RE)) terms.push(m[1].trim());
    const rest = q.replace(QUOTED_RE, ' ');
    for (const w of rest.match(WORD_RE) || []) terms.push(w);

    const seen = new Set();
    const out = [];
    for (let t of terms) {
      t = t.trim();
      if (!t) continue;
      const key = t.toLowerCase();
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(t);
    }
    return out;
  }

  function ftsExpr(match, fulltext) {
    return fulltext ? match : '{title abstract authors_text categories_text} : (' + match + ')';
  }

  function placeholders(n) {
    return new Array(n).fill('?').join(',');
  }

  function coverFor(issueID) {
    return '/covers/' + String(issueID - 1).padStart(3, '0') + '.jpg';
  }

  function coverURL(name) {
    return '/covers/' + name;
  }

  function decodeRefs(raw) {
    if (!raw) return [];
    try {
      const v = JSON.parse(raw);
      return Array.isArray(v) ? v : [];
    } catch (_) {
      return [];
    }
  }

  function intParam(raw, def) {
    if (raw === null || raw === undefined || raw === '') return def;
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) ? n : def;
  }

  function boolParam(raw, def) {
    switch (String(raw == null ? '' : raw).trim().toLowerCase()) {
      case '1': case 'true': case 'on': case 'yes': return true;
      case '0': case 'false': case 'off': case 'no': return false;
    }
    return def;
  }

  function intParams(raw) {
    const out = [];
    for (const chunk of String(raw == null ? '' : raw).split(',')) {
      const s = chunk.trim();
      if (!s) continue;
      const n = Number.parseInt(s, 10);
      if (Number.isFinite(n) && n > 0) out.push(n);
    }
    return out;
  }

  function toObjects(rs) {
    const cols = rs.columns;
    const rows = rs.rows;
    const out = new Array(rows.length);
    for (let i = 0; i < rows.length; i++) {
      const row = {};
      for (let c = 0; c < cols.length; c++) row[cols[c]] = rows[i][c];
      out[i] = row;
    }
    return out;
  }

  function createNativeApi(options) {
    const batch = options.batch;
    const clock = options.now || (() => performance.now());
    const pdfAvailable = !!options.pdfAvailable;

    async function run(stmts) {
      const results = await batch(stmts.map(s => ({ sql: s.sql, params: s.params || [] })));
      return results.map(toObjects);
    }

    async function one(sql, params) {
      const rows = (await run([{ sql, params }]))[0];
      return rows.length ? rows[0] : null;
    }

    async function scalar(sql, params) {
      const r = await one(sql, params);
      if (!r) return null;
      const k = Object.keys(r)[0];
      return r[k];
    }

    async function mergeAuthorIDs(ids) {
      if (!ids.length) return ids;
      const names = (await run([{
        sql: 'SELECT DISTINCT name FROM authors WHERE id IN (' + placeholders(ids.length) + ')',
        params: ids,
      }]))[0].map(r => r.name);
      if (!names.length) return ids;
      return (await run([{
        sql: 'SELECT id FROM authors WHERE name IN (' + placeholders(names.length) + ') ORDER BY id',
        params: names,
      }]))[0].map(r => r.id);
    }

    async function search(input) {
      const started = clock();
      const q = {
        q: input.q || '',
        mode: ['any', 'all', 'phrase'].includes(input.mode) ? input.mode : 'any',
        prefix: !!input.prefix,
        fulltext: input.fulltext !== false,
        sort: ['relevance', 'oldest', 'title', 'newest'].includes(input.sort) ? input.sort : 'relevance',
        page: Math.max(1, Number(input.page) || 1),
        per: (Number(input.per) || 0) >= 1 ? Math.min(MAX_PER_PAGE, Number(input.per)) : 20,
        years: input.years || [],
        cats: input.cats || [],
        authors: input.authors || [],
        rubriche: input.rubriche || [],
      };

      let auths = q.authors;
      if (auths.length) auths = await mergeAuthorIDs(auths);

      const built = buildMatch(q.q, q.mode, q.prefix);
      const match = built.match ? ftsExpr(built.match, q.fulltext) : '';
      const terms = built.terms;

      const echo = {
        q: q.q, mode: q.mode, prefix: q.prefix, fulltext: q.fulltext,
        sort: q.sort, years: q.years, cats: q.cats, authors: auths, rubriche: q.rubriche,
      };
      const empty = () => ({
        total: 0, page: q.page, per: q.per, pages: 0,
        took_ms: round2(clock() - started), terms, query: echo, results: [],
      });
      if (q.q !== '' && match === '') return empty();

      const where = [];
      const args = [];
      if (match) { where.push('search MATCH ?'); args.push(match); }
      if (q.years.length) {
        where.push('a.year IN (' + placeholders(q.years.length) + ')');
        args.push(...q.years);
      }
      if (q.cats.length) {
        where.push('a.id IN (SELECT article_id FROM article_categories WHERE category_id IN (' +
          placeholders(q.cats.length) + '))');
        args.push(...q.cats);
      }
      if (auths.length) {
        where.push('a.id IN (SELECT article_id FROM article_authors WHERE author_id IN (' +
          placeholders(auths.length) + '))');
        args.push(...auths);
      }
      if (q.rubriche.length) {
        where.push('a.rubrica_id IN (' + placeholders(q.rubriche.length) + ')');
        args.push(...q.rubriche);
      }

      const join = match ? ' JOIN search ON search.rowid = a.id' : '';
      const whereSQL = where.length ? ' WHERE ' + where.join(' AND ') : '';

      let order;
      if (match && q.sort === 'relevance') {
        order = 'bm25(search, ' + FT_WEIGHTS + '), a.year DESC, a.number DESC, a.seq ASC';
      } else if (q.sort === 'oldest') {
        order = 'a.year ASC, a.number ASC, a.seq ASC';
      } else if (q.sort === 'title') {
        order = 'a.title COLLATE NOCASE ASC';
      } else {
        order = 'a.year DESC, a.number DESC, a.seq ASC';
      }

      const snippetSQL = match ? ", snippet(search, -1, char(1), char(2), '…', ?) AS snippet" : ', NULL AS snippet';
      const rowArgs = [];
      if (match) rowArgs.push(SNIPPET_TOKENS);
      rowArgs.push(...args, q.per, (q.page - 1) * q.per);

      const results = await run([
        { sql: 'SELECT COUNT(*) AS n FROM articles a' + join + whereSQL, params: args },
        {
          sql: 'SELECT a.id, a.title, a.abstract, a.authors_json, a.categories_json, ' +
            'a.year, a.number, a.month, a.rubrica_id, a.iso, a.file, a.issue_id, ' +
            'length(a.body) AS body_len' + snippetSQL + ' FROM articles a' + join + whereSQL +
            ' ORDER BY ' + order + ' LIMIT ? OFFSET ?',
          params: rowArgs,
        },
      ]);

      const total = results[0][0].n;
      const list = results[1].map(r => {
        const item = {
          id: r.id,
          title: r.title,
          abstract: r.abstract == null ? '' : r.abstract,
          authors: decodeRefs(r.authors_json),
          categories: decodeRefs(r.categories_json),
          year: r.year,
          number: r.number,
          month: r.month,
          rubrica_id: r.rubrica_id == null ? 0 : r.rubrica_id,
          iso: r.iso,
          file: r.file,
          cover: coverFor(r.issue_id),
          body_len: r.body_len,
          snippet: r.snippet == null ? null : renderMarked(r.snippet),
        };
        return item;
      });

      return {
        total, page: q.page, per: q.per,
        pages: Math.floor((total + q.per - 1) / q.per),
        took_ms: round2(clock() - started),
        terms, query: echo, results: list,
      };
    }

    async function article(id, params) {
      const q = params.get('q') || '';
      const mode = params.get('mode') || 'any';
      const prefix = boolParam(params.get('prefix'), false);

      const stmts = [{
        sql: 'SELECT a.id, a.title, a.abstract, a.authors_json, a.categories_json, ' +
          'a.year, a.number, a.month, a.issue_id, a.rubrica_id, a.file, a.iso, a.size, ' +
          'a.seq, a.body, i.cover, rb.name AS rubrica ' +
          'FROM articles a JOIN issues i ON i.id = a.issue_id ' +
          'LEFT JOIN rubriche rb ON rb.id = a.rubrica_id WHERE a.id = ?',
        params: [id],
      }];
      const built = buildMatch(q, mode, prefix);
      const match = built.match ? ftsExpr(built.match, true) : '';
      const hlIndex = stmts.length;
      if (match) {
        stmts.push({
          // L'id arriva solo da /^\/api\/article\/(\d+)$/ ed è un intero
          // validato: inlinearlo evita un caso limite di node:sqlite con i
          // parametri su rowid delle tabelle FTS5 esterne.
          sql: 'SELECT highlight(search, 4, char(1), char(2)) AS h FROM search ' +
            'WHERE rowid = ' + Number(id) + ' AND search MATCH ?',
          params: [match],
        });
      }
      const posIndex = stmts.length;
      stmts.push({ sql: 'SELECT count(*) AS n FROM articles WHERE issue_id = ? AND seq <= ?', params: null });
      const totIndex = stmts.length;
      stmts.push({ sql: 'SELECT count(*) AS n FROM articles WHERE issue_id = ?', params: null });
      const prevIndex = stmts.length;
      stmts.push({
        sql: 'SELECT id, title FROM articles WHERE issue_id = ? AND seq < ? ORDER BY seq DESC LIMIT 1',
        params: null,
      });
      const nextIndex = stmts.length;
      stmts.push({
        sql: 'SELECT id, title FROM articles WHERE issue_id = ? AND seq > ? ORDER BY seq ASC LIMIT 1',
        params: null,
      });

      // The article row is needed to fill the issue/seq parameters of the
      // remaining statements, so the first query runs on its own.
      const first = (await run([stmts[0]]))[0];
      if (!first.length) throw notFound('articolo non trovato');
      const a = first[0];

      stmts[posIndex].params = [a.issue_id, a.seq];
      stmts[totIndex].params = [a.issue_id];
      stmts[prevIndex].params = [a.issue_id, a.seq];
      stmts[nextIndex].params = [a.issue_id, a.seq];

      const rest = await run(stmts.slice(1));
      let idx = 0;
      let highlight = null;
      if (match) highlight = rest[idx++][0] || null;
      const position = rest[idx++][0].n;
      const total = rest[idx++][0].n;
      const prevRow = rest[idx++][0] || null;
      const nextRow = rest[idx++][0] || null;

      const body = a.body == null ? '' : a.body;
      let bodyHTML = body ? paragraphsHTML(body) : null;
      let hasMarks = false;
      if (body && highlight && highlight.h != null) {
        bodyHTML = paragraphsHTML(highlight.h);
        hasMarks = highlight.h.includes('\x01');
      }

      return {
        id: a.id,
        title: a.title,
        abstract: a.abstract == null ? '' : a.abstract,
        authors: decodeRefs(a.authors_json),
        categories: decodeRefs(a.categories_json),
        year: a.year,
        number: a.number,
        month: a.month,
        issue_id: a.issue_id,
        issue_cover: a.cover == null ? null : coverURL(a.cover),
        rubrica: a.rubrica == null ? null : a.rubrica,
        rubrica_id: a.rubrica_id == null ? 0 : a.rubrica_id,
        file: a.file,
        iso: a.iso,
        size: a.size,
        seq: a.seq,
        body_len: [...body].length,
        body_html: bodyHTML,
        body_has_marks: hasMarks,
        position,
        issue_total: total,
        prev: prevRow ? { id: prevRow.id, title: prevRow.title } : null,
        next: nextRow ? { id: nextRow.id, title: nextRow.title } : null,
      };
    }

    async function issue(id) {
      const first = await run([{
        sql: 'SELECT id, number, year, month, cover FROM issues WHERE id = ?',
        params: [id],
      }]);
      if (!first[0].length) throw notFound('numero non trovato');
      const iss = first[0][0];

      const arts = (await run([{
        sql: 'SELECT a.id, a.title, a.abstract, a.authors_json, a.categories_json, ' +
          'a.file, a.iso, a.seq, (a.body IS NOT NULL AND length(a.body) > 0) AS has_body, ' +
          'rb.name AS rubrica FROM articles a LEFT JOIN rubriche rb ON rb.id = a.rubrica_id ' +
          'WHERE a.issue_id = ? ORDER BY a.seq ASC, a.id ASC',
        params: [id],
      }]))[0];

      return {
        id: iss.id,
        number: iss.number,
        year: iss.year,
        month: iss.month,
        cover: iss.cover == null ? null : coverURL(iss.cover),
        articles: arts.map(r => ({
          id: r.id,
          title: r.title,
          abstract: r.abstract == null ? '' : r.abstract,
          authors: decodeRefs(r.authors_json),
          categories: decodeRefs(r.categories_json),
          file: r.file,
          iso: r.iso,
          seq: r.seq,
          has_body: !!r.has_body,
          rubrica: r.rubrica == null ? null : r.rubrica,
        })),
      };
    }

    async function volumes() {
      return (await run([{
        sql: 'SELECT i.year, count(DISTINCT i.id) AS issues, count(a.id) AS articles, ' +
          'min(i.number) AS first_number, max(i.number) AS last_number, ' +
          '(SELECT x.id FROM issues x WHERE x.year = i.year ORDER BY x.number LIMIT 1) AS first_id ' +
          'FROM issues i LEFT JOIN articles a ON a.issue_id = i.id ' +
          'GROUP BY i.year ORDER BY i.year',
        params: [],
      }]))[0];
    }

    async function issuesByYear(year) {
      const rows = (await run([{
        sql: 'SELECT i.id, i.number, i.year, i.month, i.cover, count(a.id) AS articles ' +
          'FROM issues i LEFT JOIN articles a ON a.issue_id = i.id ' +
          'WHERE i.year = ? GROUP BY i.id ORDER BY i.number',
        params: [year],
      }]))[0];
      return rows.map(r => ({
        id: r.id, number: r.number, year: r.year, month: r.month,
        cover: r.cover == null ? null : coverURL(r.cover),
        articles: r.articles,
      }));
    }

    async function authors() {
      return (await run([{
        sql: 'SELECT min(id) AS id, name, min(sort) AS sort, sum(n) AS n ' +
          'FROM authors GROUP BY name HAVING sum(n) > 0 ORDER BY sort',
        params: [],
      }]))[0];
    }

    async function categories() {
      return (await run([{
        sql: 'SELECT id, name, n FROM categories ORDER BY name', params: [],
      }]))[0];
    }

    async function rubriche() {
      return (await run([{
        sql: 'SELECT id, name, n FROM rubriche ORDER BY id', params: [],
      }]))[0];
    }

    async function authorDetail(id) {
      const a = await one('SELECT name, n FROM authors WHERE id = ?', [id]);
      if (!a) throw notFound('autore non trovato');
      const ids = (await run([{
        sql: 'SELECT id FROM authors WHERE name = ? ORDER BY id', params: [a.name],
      }]))[0].map(r => r.id);

      let n = a.n;
      const total = await scalar('SELECT sum(n) AS n FROM authors WHERE id IN (' +
        placeholders(ids.length) + ')', ids);
      if (total != null) n = total;

      const res = await search({ authors: ids, per: MAX_PER_PAGE, sort: 'newest' });
      return { id, name: a.name, n, articles: res.results };
    }

    async function categoryDetail(id) {
      const c = await one('SELECT id, name, n FROM categories WHERE id = ?', [id]);
      if (!c) throw notFound('categoria non trovata');
      const res = await search({ cats: [id], per: MAX_PER_PAGE, sort: 'newest' });
      return { id: c.id, name: c.name, n: c.n, articles: res.results };
    }

    async function stats() {
      const r = await run([
        { sql: 'SELECT count(*) AS n FROM articles', params: [] },
        { sql: 'SELECT count(*) AS n FROM issues', params: [] },
        { sql: "SELECT count(DISTINCT name) AS n FROM authors WHERE n > 0", params: [] },
        { sql: 'SELECT count(*) AS n FROM categories', params: [] },
        { sql: 'SELECT count(*) AS n FROM articles WHERE body IS NOT NULL AND length(body) > 0', params: [] },
        { sql: 'SELECT min(year) AS a, max(year) AS b FROM issues', params: [] },
        { sql: 'SELECT key, value FROM meta', params: [] },
      ]);
      const meta = {};
      for (const row of r[6]) meta[row.key] = row.value;
      return {
        articles: r[0][0].n,
        issues: r[1][0].n,
        authors: r[2][0].n,
        categories: r[3][0].n,
        with_text: r[4][0].n,
        first_year: r[5][0].a ?? 0,
        last_year: r[5][0].b ?? 0,
        meta,
        pdf_available: pdfAvailable,
      };
    }

    async function handle(pathWithQuery) {
      const url = new URL(pathWithQuery, 'https://offline.invalid');
      const p = url.pathname;

      if (p === '/api/stats') return stats();
      if (p === '/api/volumes') return volumes();
      if (p === '/api/issues') {
        const year = intParam(url.searchParams.get('year'), NaN);
        if (!Number.isFinite(year)) return [];
        return issuesByYear(year);
      }
      if (p === '/api/authors') return authors();
      if (p === '/api/categories') return categories();
      if (p === '/api/rubriche') return rubriche();
      if (p === '/api/search') {
        const s = url.searchParams;
        return search({
          q: s.get('q') || '',
          mode: s.get('mode') || '',
          prefix: boolParam(s.get('prefix'), false),
          fulltext: boolParam(s.get('fulltext'), true),
          sort: s.get('sort') || '',
          page: intParam(s.get('page'), 1),
          per: intParam(s.get('per'), 20),
          years: intParams(s.get('years')),
          cats: intParams(s.get('cats')),
          authors: intParams(s.get('authors')),
          rubriche: intParams(s.get('rubriche')),
        });
      }

      let m = p.match(/^\/api\/article\/(\d+)$/);
      if (m) return article(Number(m[1]), url.searchParams);
      m = p.match(/^\/api\/issue\/(\d+)$/);
      if (m) return issue(Number(m[1]));
      m = p.match(/^\/api\/author\/(\d+)$/);
      if (m) return authorDetail(Number(m[1]));
      m = p.match(/^\/api\/category\/(\d+)$/);
      if (m) return categoryDetail(Number(m[1]));

      throw notFound('endpoint sconosciuto');
    }

    return { handle, search, stats, article, issue, authorDetail, categoryDetail };
  }

  function round2(ms) {
    return Math.round(ms * 10) / 10;
  }

  function notFound(message) {
    const e = new Error(message);
    e.status = 404;
    return e;
  }

  return { createNativeApi, buildMatch, parseTerms, renderMarked, paragraphsHTML };
});
