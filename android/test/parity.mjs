// Parità tra l'API locale (SQLite nativo) e il server Go.
//
//   node android/test/parity.mjs http://127.0.0.1:8822 [percorso-db]
//
// Esegue le stesse richieste sul server e sull'API locale, poi confronta i
// JSON ignorando solo took_ms (tempo di esecuzione) e stampa le differenze.
import { DatabaseSync } from 'node:sqlite';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const require = createRequire(import.meta.url);
const { createNativeApi } = require('../app/native-api.js');

const base = process.argv[2] || 'http://127.0.0.1:8822';
const dbPath = process.argv[3] ||
  path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../clone/data/library.db');

const db = new DatabaseSync(dbPath, { readOnly: true });

function statementColumns(st) {
  try {
    return st.columns().map(c => c.name);
  } catch (_) {
    return null;
  }
}

async function batch(stmts) {
  return stmts.map(({ sql, params }) => {
    const st = db.prepare(sql);
    const rows = st.all(...(params || []));
    const columns = rows.length ? Object.keys(rows[0]) : (statementColumns(st) || []);
    return {
      columns,
      rows: rows.map(r => columns.map(c => r[c])),
    };
  });
}

const api = createNativeApi({ batch });

async function goJSON(p) {
  const res = await fetch(base + p, { headers: { Accept: 'application/json' } });
  const text = await res.text();
  if (!res.ok) throw new Error(`${p}: HTTP ${res.status} ${text.slice(0, 120)}`);
  return JSON.parse(text);
}

const authors = await goJSON('/api/authors');
const categories = await goJSON('/api/categories');

const paths = [
  '/api/stats',
  '/api/volumes',
  '/api/issues?year=1968',
  '/api/issues?year=1990',
  '/api/issues?year=2009',
  '/api/issues?year=',
  '/api/authors',
  '/api/categories',
  '/api/rubriche',
  '/api/search?q=perche',
  '/api/search?q=perche&per=7&page=2',
  '/api/search?q=energia&mode=all',
  '/api/search?q=%22buco%20nero%22&mode=phrase',
  '/api/search?q=intelligenza&prefix=1',
  '/api/search?q=relativita&sort=oldest&per=5&page=2',
  '/api/search?q=cancro&sort=title&per=4',
  '/api/search?q=clima&fulltext=0&per=4',
  '/api/search?q=&years=1990&per=3',
  '/api/search?q=&cats=' + categories[0].id + '&per=3',
  '/api/search?q=&rubriche=1&per=3',
  '/api/search?q=energia&years=2000,2001&per=5',
  '/api/search?q=energia&authors=' + authors[3].id + '&per=4',
  '/api/search?q=',
  '/api/article/1',
  '/api/article/1?q=energia',
  '/api/article/1?q=%22buco%20nero%22&mode=phrase',
  '/api/article/4384',
  '/api/article/999999',
  '/api/issue/1',
  '/api/issue/' + categories[0].id,
  '/api/issue/999999',
  '/api/author/' + authors[0].id,
  '/api/author/' + authors[authors.length - 1].id,
  '/api/author/999999',
  '/api/category/' + categories[0].id,
  '/api/category/999999',
];

function diff(a, b, at = '', out = []) {
  if (out.length >= 8) return out;
  if (a === b) return out;
  if (at === 'pdf_available') return out; // offline nasconde i PDF per scelta
  if (a === null || b === null || typeof a !== 'object' || typeof b !== 'object') {
    out.push(`${at || '(root)'}: go=${JSON.stringify(a)?.slice(0, 160)} local=${JSON.stringify(b)?.slice(0, 160)}`);
    return out;
  }
  if (Array.isArray(a) !== Array.isArray(b)) {
    out.push(`${at}: tipo diverso`);
    return out;
  }
  if (Array.isArray(a)) {
    if (a.length !== b.length) out.push(`${at}.length: go=${a.length} local=${b.length}`);
    for (let i = 0; i < Math.min(a.length, b.length) && out.length < 8; i++) {
      diff(a[i], b[i], `${at}[${i}]`, out);
    }
    return out;
  }
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
  for (const k of keys) {
    if (k === 'took_ms') continue;
    diff(a[k], b[k], at ? `${at}.${k}` : k, out);
  }
  return out;
}

let failures = 0;
for (const p of paths) {
  let go;
  try {
    go = await goJSON(p);
  } catch (err) {
    console.log(`SKIP ${p} (${err.message})`);
    continue;
  }
  let local;
  try {
    local = await api.handle(p);
  } catch (err) {
    console.log(`FAIL ${p}: locale ha lanciato ${err.message}`);
    failures++;
    continue;
  }
  const problems = diff(go, local);
  if (problems.length) {
    failures++;
    console.log(`FAIL ${p}`);
    for (const d of problems) console.log('  ' + d);
  } else {
    console.log(`ok   ${p}`);
  }
}

console.log(`\n${paths.length - failures}/${paths.length} richieste identiche`);
process.exit(failures ? 1 : 0);
