import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { join } from 'node:path';

// Rules of the team that are easy to break without noticing.

const folder = (relative) => fileURLToPath(new URL(relative, import.meta.url));
const moduleDir = folder('../../assets/js/graph/');
const moduleFiles = readdirSync(moduleDir).filter((name) => name.endsWith('.js')).map((name) => join(moduleDir, name));
const css = folder('../../assets/css/graph.css');
const devDir = folder('../../dev/');
const devFiles = [join(devDir, 'graph-harness.html'), join(devDir, 'graph-fixtures.mjs'), ...readdirSync(join(devDir, 'fixtures')).filter((name) => name.startsWith('graph-')).map((name) => join(devDir, 'fixtures', name))];
const testDir = folder('./');
const testFiles = readdirSync(testDir).filter((name) => /\.(mjs|js)$/.test(name)).map((name) => join(testDir, name));

test('the module imports nothing from outside js/graph', () => {
  assert.ok(moduleFiles.length >= 8);
  for (const file of moduleFiles) {
    const source = readFileSync(file, 'utf8');
    for (const match of source.matchAll(/(?:^|\n)\s*(?:import|export)\s[^'"\n]*?from\s+['"]([^'"]+)['"]/g)) {
      assert.match(match[1], /^\.\/[a-z-]+\.js$/, `${file} imports ${match[1]}`);
    }
    assert.ok(!/\bfetch\s*\(|XMLHttpRequest|localStorage|sessionStorage/.test(source), `${file} fetches or stores something itself`);
  }
});

test('layout, model, routing and headline code is pure: no DOM', () => {
  for (const name of ['model.js', 'flow-layout.js', 'focus-layout.js', 'routing.js', 'headline.js', 'text.js']) {
    const source = readFileSync(join(moduleDir, name), 'utf8');
    assert.ok(!/\bdocument\b|\bwindow\b|\bHTMLElement\b|requestAnimationFrame/.test(source), `${name} touches the DOM`);
  }
});

test('record text is never turned into HTML', () => {
  for (const file of moduleFiles) {
    const source = readFileSync(file, 'utf8');
    assert.ok(!/\.innerHTML|\.outerHTML|insertAdjacentHTML|document\.write/.test(source), `${file} builds HTML from a string`);
  }
});

test('every colour in graph.css comes from tokens.css', () => {
  const source = readFileSync(css, 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
  assert.deepEqual(source.match(/#[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/g) ?? [], []);
  const tokens = readFileSync(folder('../../assets/css/tokens.css'), 'utf8');
  const defined = new Set([...tokens.matchAll(/(--[a-z0-9-]+)\s*:/g)].map((m) => m[1]));
  for (const match of source.matchAll(/var\((--[a-z0-9-]+)/g)) {
    if (match[1].startsWith('--tg-')) continue; // the module's own, set from its script
    assert.ok(defined.has(match[1]), `${match[1]} is not a token`);
  }
  // Every rule is scoped to the module.
  for (const match of source.matchAll(/(?:^|})\s*([^@{}][^{}]*)\{/g)) {
    for (const selector of match[1].split(',')) {
      const s = selector.trim();
      if (!s || s.startsWith('@') || /^(from|to|\d+%)$/.test(s)) continue;
      assert.ok(s.startsWith('.tg'), `selector "${s}" is not scoped under .tg`);
    }
  }
});

test('no em dash and no middle dot in anything written for the graph', () => {
  // Built from their code points, so that this file does not contain them either.
  const banned = new RegExp(`[${String.fromCharCode(0x2014, 0x00b7)}]`);
  for (const file of [...moduleFiles, css, ...devFiles, ...testFiles]) {
    const source = readFileSync(file, 'utf8');
    const at = source.search(banned);
    assert.equal(at, -1, `${file}: ${JSON.stringify(source.slice(Math.max(0, at - 30), at + 10))}`);
  }
});

test('texts for people are written in both languages at the call site', () => {
  // L("English", "한국어"): the second argument of every call has Hangul in it, the first has none.
  const hangul = /[가-힣]/;
  let calls = 0;
  for (const file of moduleFiles) {
    const source = readFileSync(file, 'utf8');
    for (const match of source.matchAll(/\bL\(\s*(['"`])((?:\\.|(?!\1).)*)\1\s*,\s*(['"`])((?:\\.|(?!\3).)*)\3\s*\)/g)) {
      calls += 1;
      if (match[2] === 'en' && match[4] === 'ko') continue; // asks which language is in use
      assert.ok(!hangul.test(match[2]), `${file}: English text contains Hangul: ${match[2]}`);
      assert.ok(hangul.test(match[4]) || /^[#\d\s%$:{}.,+/()-]*$/.test(match[4].replace(/\$\{[^}]*\}/g, '')), `${file}: Korean text missing for: ${match[2]}`);
    }
  }
  assert.ok(calls > 80, `found ${calls} texts`);
});
