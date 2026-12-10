// Test-only dependency installation must stay outside tracked source, e.g.:
// npm install --prefix .pi/tasks/issue-5/r1/frontend/tooling --registry=https://registry.npmjs.org --no-audit --no-fund --ignore-scripts playwright@1.58.2
// Start the integrated app with a temporary DB under the ignored task workspace.
// BASE_URL=http://127.0.0.1:3333 PLAYWRIGHT_MODULE="$PWD/.pi/tasks/issue-5/r1/frontend/tooling/node_modules/playwright/index.mjs" node web/browser_test.mjs
// CHROME_PATH may override the local Chrome executable. No app/build dependency.
import assert from 'node:assert/strict';
import { pathToFileURL } from 'node:url';

const { chromium } = await import(process.env.PLAYWRIGHT_MODULE
  ? pathToFileURL(process.env.PLAYWRIGHT_MODULE).href : 'playwright');
const base = new URL(process.env.BASE_URL || 'http://127.0.0.1:3333');
assert.equal(base.hostname, '127.0.0.1', 'test only an explicitly local server');
assert.equal(base.protocol, 'http:');
const browser = await chromium.launch({
  executablePath: process.env.CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
});
const failures = [];
const remote = [];
let checks = 0;
const check = (name) => { checks++; console.log(`PASS ${name}`); };
const contexts = [];
const network = [];
const observations = [];
async function context(options = {}, intercept = true) {
  const ctx = await browser.newContext(options);
  const id = contexts.length;
  contexts.push(ctx);
  ctx.on('request', (request) => {
    if (new URL(request.url()).origin !== base.origin) remote.push(request.url());
  });
  ctx.on('response', (response) => observations.push((async () => {
    const request = response.request();
    const headers = await request.allHeaders();
    network.push({ context: id, intercepted: intercept, method: request.method(),
      path: new URL(request.url()).pathname, status: response.status(),
      origin: headers.origin ?? null, referer: headers.referer ?? null,
      htmx: headers['hx-request'] ?? null, cookiePresent: Boolean(headers.cookie) });
  })()));
  if (intercept) {
    await ctx.route('**/*', async (route) => {
      if (new URL(route.request().url()).origin !== base.origin) await route.abort();
      else await route.continue();
    });
  }
  ctx.on('page', (page) => page.on('pageerror', (error) => failures.push(error.message)));
  return ctx;
}
const url = (path) => new URL(path, base).href;
async function enhanced(page) {
  await page.waitForFunction(() => window.htmx?.version === '2.0.11');
}
async function focused(page, selector) {
  await page.waitForFunction((s) => document.activeElement?.matches(s), selector);
}
async function post(page, name, status) {
  await page.locator('#nome').fill(name);
  const response = page.waitForResponse((r) => r.url() === url('/componentes') && r.request().method() === 'POST');
  await page.getByRole('button', { name: 'Validar exemplo' }).click();
  const result = await response;
  assert.equal(result.status(), status);
  await page.locator(status === 422 ? '#error-summary' : '#preview-status').waitFor();
  return result;
}
// Fetch an encoded body, bypassing input[type=text] control sanitization without
// overriding Origin/Referer/Cookie. Chrome supplies those headers naturally.
async function encodedPost(page, name, fragment, status) {
  const pending = page.waitForResponse((r) => r.url() === url('/componentes') && r.request().method() === 'POST');
  const parsed = await page.evaluate(async ({ name, fragment }) => {
    const csrf = document.querySelector('meta[name="csrf-token"]').content;
    const body = new URLSearchParams({ nome: name, csrf_token: csrf }).toString();
    const response = await fetch('/componentes', {
      method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded', ...(fragment ? { 'HX-Request': 'true' } : {}) },
      body,
    });
    const text = await response.text();
    const doc = new DOMParser().parseFromString(text, 'text/html');
    return { status: response.status, text, value: doc.querySelector('#nome')?.value,
      csrfPreserved: doc.querySelector('input[name="csrf_token"]')?.value === csrf,
      summary: Boolean(doc.querySelector('#error-summary')),
      fieldError: Boolean(doc.querySelector('#nome-error')),
      invalid: doc.querySelector('#nome')?.getAttribute('aria-invalid'),
      executed: window.injected };
  }, { name, fragment });
  const response = await pending;
  const headers = await response.request().allHeaders();
  assert.equal(headers.origin, base.origin, 'naturally generated same-origin Origin');
  assert.ok(headers.cookie, 'authentic browser cookie accompanies encoded POST');
  assert.equal(headers['hx-request'], fragment ? 'true' : undefined);
  assert.equal(parsed.status, status);
  assert.equal(response.status(), status);
  assert.equal(parsed.executed, undefined);
  if (status === 400) {
    assert.equal(parsed.text, 'invalid form\n', 'sanitized error has no submitted text');
    assert.ok(!parsed.text.includes('CONTROL_SENTINEL'));
    assert.equal(parsed.value, undefined);
  } else {
    assert.equal(parsed.value, name, 'exact submitted value after browser HTML parsing');
    assert.ok(parsed.csrfPreserved && parsed.summary && parsed.fieldError);
    assert.equal(parsed.invalid, 'true');
    assert.equal(/<!doctype html>/i.test(parsed.text), !fragment);
    assert.ok(!/<script>window\.injected/.test(parsed.text));
    assert.match(response.headers().vary, /HX-Request/i);
  }
}
// Measure rendered colors, including ancestor backgrounds, instead of asserting
// palette constants alone. The shipped stylesheet has no translucent text fills.
async function contrast(page) {
  const result = await page.evaluate(() => {
    const rgb = (s) => s.match(/[\d.]+/g).slice(0, 3).map(Number);
    const luminance = (color) => rgb(color).map((x) => {
      const v = x / 255;
      return v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4;
    }).reduce((sum, x, i) => sum + x * [.2126, .7152, .0722][i], 0);
    const ratio = (a, b) => {
      const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
      return (hi + .05) / (lo + .05);
    };
    const background = (el) => {
      while (el) {
        const color = getComputedStyle(el).backgroundColor;
        if (color !== 'rgba(0, 0, 0, 0)' && color !== 'transparent') return color;
        el = el.parentElement;
      }
      return getComputedStyle(document.body).backgroundColor;
    };
    const issues = [];
    let minimum = Infinity;
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    let node;
    while ((node = walker.nextNode())) {
      const el = node.parentElement;
      if (!node.textContent.trim() || !el.checkVisibility() || ['SCRIPT', 'STYLE'].includes(el.tagName)) continue;
      const style = getComputedStyle(el);
      const value = ratio(style.color, background(el));
      minimum = Math.min(minimum, value);
      const large = parseFloat(style.fontSize) >= 24 || (parseFloat(style.fontSize) >= 18.66 && parseInt(style.fontWeight) >= 700);
      if (value < (large ? 3 : 4.5)) issues.push([node.textContent.trim(), value]);
    }
    const input = document.querySelector('#nome');
    const inputStyle = getComputedStyle(input);
    const boundary = ratio(inputStyle.borderTopColor, background(input.parentElement));
    const focus = ratio(inputStyle.outlineColor, background(input.parentElement));
    return { issues, minimum, boundary, focus, outline: inputStyle.outlineStyle, width: inputStyle.outlineWidth };
  });
  assert.deepEqual(result.issues, []);
  assert.ok(result.boundary >= 3, JSON.stringify(result));
  assert.ok(result.focus >= 3 && result.outline !== 'none' && parseFloat(result.width) >= 2, JSON.stringify(result));
  console.log('Computed contrast', JSON.stringify(result));
}

try {
  console.log('Environment', JSON.stringify({ node: process.version, chrome: browser.version(), base: base.href }));
  const ctx = await context({ colorScheme: 'light' });
  const page = await ctx.newPage();
  const resources = new Set();
  page.on('response', (r) => resources.add(new URL(r.url()).pathname));
  const first = await page.goto(url('/'));
  assert.equal(first.status(), 200);
  assert.equal(first.headers()['referrer-policy'], 'same-origin');
  assert.match(first.headers()['content-security-policy'], /script-src 'self'/);
  assert.ok(!first.headers()['content-security-policy'].includes('unsafe-'));
  await enhanced(page);
  assert.equal(await page.locator('html').getAttribute('data-theme'), 'dark');
  assert.deepEqual(await page.evaluate(() => ({
    eval: htmx.config.allowEval, scripts: htmx.config.allowScriptTags,
    self: htmx.config.selfRequestsOnly, indicators: htmx.config.includeIndicatorStyles,
  })), { eval: false, scripts: false, self: true, indicators: false });
  assert.equal(await page.locator('style').count(), 0);
  check('dark default despite light OS; effective HTMX config and strict CSP');

  await page.keyboard.press('Tab');
  await focused(page, '.skip-link');
  await page.keyboard.press('Enter');
  await focused(page, '#main-content');
  const toggle = page.locator('#theme-toggle');
  await toggle.focus();
  await page.keyboard.press('Space');
  assert.equal(await page.locator('html').getAttribute('data-theme'), 'light');
  assert.equal(await toggle.getAttribute('aria-pressed'), 'true');
  await page.reload();
  await enhanced(page);
  assert.equal(await page.locator('html').getAttribute('data-theme'), 'light');
  check('skip link and keyboard theme control; light persistence on reload');

  const navigation = page.waitForResponse((r) => r.url() === url('/componentes') && r.request().headers()['hx-request'] === 'true');
  await page.locator('nav a[href="/componentes"]').focus();
  await page.keyboard.press('Enter');
  const fragment = await navigation;
  const fragmentText = await fragment.text();
  assert.ok(!/<(?:html|head|body|script)\b/i.test(fragmentText));
  assert.match(fragment.headers().vary, /HX-Request/i);
  await focused(page, '#main-content h1');
  assert.equal(await page.title(), 'Componentes · Peculi');
  assert.equal(await page.locator('[aria-current="page"]').textContent(), 'Componentes');
  assert.equal(await page.locator('html').getAttribute('data-theme'), 'light');
  await page.goBack();
  await page.waitForURL((location) => location.pathname === '/');
  await focused(page, '#main-content h1');
  assert.equal(await page.title(), 'Painel · Peculi');
  await page.goForward();
  await page.waitForURL(url('/componentes'));
  await focused(page, '#main-content h1');
  assert.equal(await page.title(), 'Componentes · Peculi');
  assert.equal(await page.locator('#theme-toggle').getAttribute('aria-pressed'), 'true');
  check('keyboard HTMX navigation, fragment, current state, focus and cached back/forward');

  // Force a real history cache miss and verify the shell/meta survive restoration.
  await page.locator('nav a[href="/dados"]').click();
  await focused(page, '#main-content h1');
  await page.evaluate(() => sessionStorage.removeItem('htmx-history-cache'));
  const restore = page.waitForResponse((r) => r.request().headers()['hx-history-restore-request'] === 'true');
  await page.goBack();
  const restored = await restore;
  assert.match(await restored.text(), /<!doctype html>/i);
  await focused(page, '#main-content h1');
  assert.equal(await page.title(), 'Componentes · Peculi');
  assert.equal(await page.locator('meta[name="csrf-token"]').count(), 1);
  assert.equal(await page.locator('#theme-toggle').count(), 1);
  assert.equal(await page.locator('html').getAttribute('data-theme'), 'light');
  check('history cache miss requests full HTML and preserves outer shell/theme');

  const malicious = '  "><script>window.injected=true</script>😀' + ' '.repeat(81);
  const invalid = await post(page, malicious, 422);
  assert.equal(await page.locator('#nome').inputValue(), malicious);
  assert.equal(await page.locator('#nome').getAttribute('aria-invalid'), 'true');
  assert.match(await page.locator('#nome').getAttribute('aria-describedby'), /nome-error/);
  assert.equal(invalid.request().headers()['x-csrf-token'], await page.locator('meta[name="csrf-token"]').getAttribute('content'));
  assert.equal(await page.locator('input[name="csrf_token"]').inputValue(), await page.locator('meta[name="csrf-token"]').getAttribute('content'));
  await focused(page, '#error-summary');
  await page.keyboard.press('Tab');
  await focused(page, '#error-summary a');
  await page.keyboard.press('Enter');
  await focused(page, '#nome');
  assert.equal(await page.evaluate(() => window.injected), undefined);
  await page.evaluate(() => {
    const script = document.createElement('script');
    script.textContent = 'window.cspInjected = true';
    document.body.append(script);
  });
  assert.equal(await page.evaluate(() => window.cspInjected), undefined);
  check('422 swap preserves escaped malicious input, CSRF, error semantics and keyboard focus; CSP blocks inline execution');

  assert.equal(await page.locator('#nome').getAttribute('maxlength'), null);
  await post(page, '😀'.repeat(81), 422);
  assert.equal(await page.locator('#nome').inputValue(), '😀'.repeat(81));
  await post(page, '😀'.repeat(80), 200);
  assert.equal(await page.locator('#nome').inputValue(), '😀'.repeat(80));
  await focused(page, '#preview-status');
  await post(page, '  Nome de exemplo  ', 200);
  assert.equal(await page.locator('#nome').inputValue(), '  Nome de exemplo  ');
  await post(page, ' '.repeat(5), 422);
  assert.equal(await page.locator('#nome').inputValue(), ' '.repeat(5));
  check('80/81 non-BMP code points; exact whitespace preservation and all-whitespace rejection');

  let release;
  let reached;
  const gate = new Promise((resolve) => { release = resolve; });
  const intercepted = new Promise((resolve) => { reached = resolve; });
  const delay = async (route) => {
    if (route.request().method() === 'POST') { reached(); await gate; }
    await route.continue();
  };
  await page.route(url('/componentes'), delay);
  await page.locator('#nome').fill('Exemplo de carregamento');
  const loaded = page.waitForResponse((r) => r.request().method() === 'POST');
  await page.getByRole('button', { name: 'Validar exemplo' }).click();
  await intercepted;
  await page.locator('#form-loading').waitFor({ state: 'visible' });
  assert.equal(await page.getByRole('button', { name: 'Validar exemplo' }).isDisabled(), true);
  release();
  assert.equal((await loaded).status(), 200);
  await page.locator('#preview-status').waitFor();
  await page.locator('#form-loading').waitFor({ state: 'hidden' });
  await page.unroute(url('/componentes'), delay);
  check('observed delayed-request loading indicator and disabled submit lifecycle');

  for (const theme of ['light', 'dark']) {
    if (await page.locator('html').getAttribute('data-theme') !== theme) await toggle.click();
    await page.locator('#nome').focus();
    await page.keyboard.press('Tab');
    await page.keyboard.press('Shift+Tab');
    await focused(page, '#nome');
    await contrast(page);
    await page.setViewportSize({ width: 360, height: 800 });
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
    await page.setViewportSize({ width: 1280, height: 900 });
  }
  await page.reload();
  assert.equal(await page.locator('html').getAttribute('data-theme'), 'dark');
  await page.evaluate(() => document.fonts.ready);
  assert.equal(await page.evaluate(() => document.fonts.check('16px Nunito')), true);
  for (const asset of ['/assets/app.css', '/assets/app.js', '/assets/theme.js', '/assets/htmx-2.0.11.min.js', '/assets/nunito-latin.woff2']) assert.ok(resources.has(asset), asset);
  check('both themes computed text/boundary/focus contrast, mobile overflow, dark persistence and local Nunito/assets');

  for (const failure of ['read', 'write', 'both']) {
    const fallback = await context();
    await fallback.addInitScript((mode) => {
      const get = Storage.prototype.getItem;
      const set = Storage.prototype.setItem;
      Storage.prototype.getItem = function (key) {
        if (this === localStorage && mode !== 'write') throw new DOMException('Unavailable', 'SecurityError');
        return get.call(this, key);
      };
      Storage.prototype.setItem = function (key, value) {
        if (this === localStorage && mode !== 'read') throw new DOMException('Unavailable', 'QuotaExceededError');
        return set.call(this, key, value);
      };
    }, failure);
    const p = await fallback.newPage();
    await p.goto(url('/'));
    await enhanced(p);
    assert.equal(await p.locator('html').getAttribute('data-theme'), 'dark');
    await p.locator('#theme-toggle').focus();
    await p.keyboard.press('Enter');
    assert.equal(await p.locator('html').getAttribute('data-theme'), 'light');
    await p.locator('nav a[href="/categorias"]').click();
    await focused(p, '#main-content h1');
    assert.equal(await p.locator('html').getAttribute('data-theme'), 'light');
    await p.reload();
    assert.equal(await p.locator('html').getAttribute('data-theme'), 'dark');
    await fallback.close();
  }
  check('localStorage read failure, write failure and combined failure keep in-memory theme usable with dark reload fallback');

  // No context/page routing in this context: observe native browser security
  // headers passively, including the 303 chain, without network interception.
  const native = await context({ javaScriptEnabled: false }, false);
  const p = await native.newPage();
  await p.goto(url('/'));
  await p.keyboard.press('Tab');
  await focused(p, '.skip-link');
  await p.keyboard.press('Enter');
  await focused(p, '#main-content');
  const full = p.waitForResponse(url('/componentes'));
  await p.locator('nav a[href="/componentes"]').click();
  assert.match(await (await full).text(), /<!doctype html>/i);
  assert.equal(await p.locator('#theme-toggle').isVisible(), false);
  // A nonempty whitespace value passes native required validation but must fail
  // server validation, separately from every HTMX swap assertion above.
  await p.getByLabel('Nome do exemplo', { exact: false }).fill('   ');
  const nativeInvalid = p.waitForResponse((r) => r.request().method() === 'POST');
  await p.locator('#nome').press('Tab');
  await focused(p, 'button[type="submit"]');
  await p.keyboard.press('Enter');
  const nativeInvalidResponse = await nativeInvalid;
  assert.equal(nativeInvalidResponse.status(), 422);
  const nativeInvalidHeaders = await nativeInvalidResponse.request().allHeaders();
  assert.equal(nativeInvalidHeaders.origin, base.origin);
  assert.ok(nativeInvalidHeaders.cookie);
  assert.equal(nativeInvalidHeaders['hx-request'], undefined);
  console.log('Native 422 passive observation', JSON.stringify({ origin: nativeInvalidHeaders.origin,
    referer: nativeInvalidHeaders.referer, cookiePresent: true, intercepted: false }));
  await p.locator('#error-summary').waitFor();
  assert.equal(await p.locator('#nome').inputValue(), '   ');
  assert.equal(await p.locator('label[for="nome"]').count(), 1);
  assert.equal(await p.locator('#nome').getAttribute('aria-invalid'), 'true');
  const descriptions = (await p.locator('#nome').getAttribute('aria-describedby')).split(' ');
  for (const id of descriptions) assert.ok((await p.locator(`#${id}`).textContent()).trim());
  await p.locator('#error-summary a').focus();
  await p.keyboard.press('Enter');
  await focused(p, '#nome');
  check('no-JS full navigation and native 422 label, descriptions, error link and keyboard usability');
  const nativeOK = p.waitForResponse((r) => r.request().method() === 'POST');
  await p.locator('#nome').fill('  Exemplo nativo  ');
  await p.locator('#nome').press('Enter');
  const nativeOKResponse = await nativeOK;
  assert.equal(nativeOKResponse.status(), 303);
  const nativeOKHeaders = await nativeOKResponse.request().allHeaders();
  assert.equal(nativeOKHeaders.origin, base.origin);
  assert.ok(nativeOKHeaders.cookie);
  assert.equal(nativeOKHeaders['hx-request'], undefined);
  console.log('Native 303 passive observation', JSON.stringify({ origin: nativeOKHeaders.origin,
    referer: nativeOKHeaders.referer, cookiePresent: true, intercepted: false }));
  await p.waitForURL(url('/componentes?sucesso=1'));
  await p.locator('#preview-status').waitFor();
  assert.ok(!p.url().includes('Exemplo'));
  check('no-JS successful form uses 303 and fixed transient confirmation');

  const probes = await context({}, false);
  const probePage = await probes.newPage();
  await probePage.goto(url('/componentes'));
  await enhanced(probePage);
  const controls = [...Array.from({ length: 32 }, (_, i) => i),
    ...Array.from({ length: 33 }, (_, i) => i + 0x7f)];
  for (const fragment of [false, true]) {
    for (const code of controls) {
      await encodedPost(probePage, `CONTROL_SENTINEL_${String.fromCodePoint(code)}_END`, fragment, 400);
    }
    console.log(`Encoded controls ${fragment ? 'HTMX' : 'full'}`, JSON.stringify({
      count: controls.length, codePoints: controls.map((n) => `U+${n.toString(16).toUpperCase().padStart(4, '0')}`),
      status: 400, sanitized: true, intercepted: false, origin: base.origin,
    }));
  }
  check('encoded real-browser POST rejects all 65 C0/C1 controls including CR/LF/NUL/DEL/U+0085; full and HTMX sanitized 400');
  const supportedInvalid = [
    ['spaces', '     '], ['NBSP', '\u00a0\u00a0'],
    ['Unicode whitespace', '\u1680\u2000\u2003\u2028\u2029\u202f\u205f\u3000'],
    ['non-BMP overlength', '😀'.repeat(81)],
    ['escaped markup overlength', '  "><script>window.injected=true</script>&\'😀' + ' '.repeat(81)],
    ['mixed whitespace overlength', '\u00a0\u2003' + 'x'.repeat(81) + '\u3000  '],
  ];
  for (const fragment of [false, true]) {
    for (const [label, value] of supportedInvalid) {
      await encodedPost(probePage, value, fragment, 422);
      console.log('Encoded exact 422', JSON.stringify({ label, fragment, codePoints: [...value].length,
        parsedValueExact: true, csrfPreserved: true, origin: base.origin, intercepted: false }));
    }
  }
  check('supported whitespace/NBSP/Unicode whitespace/non-BMP/escaped markup invalid values remain exact after full and HTMX parsing');

  await Promise.all(observations);
  console.log('Network passive observations', JSON.stringify(network));
  assert.deepEqual(remote, [], 'runtime attempted remote resources');
  assert.deepEqual(failures, [], 'uncaught browser errors');
  console.log(`PASS ${checks} browser groups; no remote requests or uncaught errors`);
} finally {
  for (const ctx of contexts) await ctx.close();
  await browser.close();
}
