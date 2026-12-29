import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const jsRoot = path.resolve(__dirname, '../js');

function listJsFiles(dir) {
  return fs
    .readdirSync(dir)
    .filter((f) => f.endsWith('.js'))
    .map((f) => path.join(dir, f));
}

test('core modules are strictly DOM-free and never import ui/ or app/', () => {
  const files = listJsFiles(path.join(jsRoot, 'core'));
  assert.ok(files.length >= 10, 'expected core modules');
  const forbidden = [
    /\bdocument\b/,
    /\bwindow\b/,
    /\bHTMLElement\b/,
    /\blocalStorage\b/,
    /\bsessionStorage\b/,
    /from\s+['"]\.\.\/(ui|app)\//,
  ];
  for (const file of files) {
    const src = fs.readFileSync(file, 'utf8');
    for (const rx of forbidden) {
      assert.equal(rx.test(src), false, `${path.basename(file)} matched forbidden pattern ${rx}`);
    }
  }
});

test('ui modules are strictly render-only (zero fetch, timers, storage, or service imports)', () => {
  const files = listJsFiles(path.join(jsRoot, 'ui'));
  assert.ok(files.length >= 10, 'expected ui modules');
  const forbidden = [
    /\bfetch\s*\(/,
    /\bXMLHttpRequest\b/,
    /\blocalStorage\b/,
    /\bsessionStorage\b/,
    /document\.cookie/,
    /\bsetInterval\b/,
    /\bsetTimeout\b/,
    /from\s+['"]\.\.\/core\/(httpClient|authService|boardService|sessionGuard|store)/,
    /from\s+['"]\.\.\/app\//,
  ];
  for (const file of files) {
    const src = fs.readFileSync(file, 'utf8');
    for (const rx of forbidden) {
      assert.equal(rx.test(src), false, `${path.basename(file)} matched forbidden pattern ${rx}`);
    }
  }
});

test('entire web/js never calls native alert(), confirm(), or prompt()', () => {
  const dirs = ['core', 'app', 'ui'];
  const forbidden = [
    /\b(?:window|globalThis)\.(?:alert|confirm|prompt)\s*\(/,
    /(?<!function\s)(?<!\.)\b(?:alert|confirm|prompt)\s*\(/,
  ];
  for (const d of dirs) {
    for (const file of listJsFiles(path.join(jsRoot, d))) {
      const src = fs.readFileSync(file, 'utf8');
      for (const rx of forbidden) {
        assert.equal(rx.test(src), false, `${d}/${path.basename(file)} calls native browser dialog`);
      }
    }
  }
});
