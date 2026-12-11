'use strict';
const assert = require('node:assert/strict');
const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const { test } = require('node:test');
const vm = require('node:vm');
const source = readFileSync(join(__dirname, 'web/login.js'), 'utf8');
const html = readFileSync(join(__dirname, 'web/login.html'), 'utf8');

const translations = readFileSync(join(__dirname, 'web/i18n.js'), 'utf8');

function setup(respond, options = {}) {
  const nodes = {};
  for (const [, id] of html.matchAll(/id="([^"]+)"/g)) {
    nodes[id] = {
      value: '', textContent: '', dataset: {}, disabled: false, listeners: {},
      addEventListener(name, handler) { this.listeners[name] = handler; },
      reportValidity: () => true,
      setCustomValidity(value) { this.validationMessage = value; },
    };
  }
  nodes.region.value = 'us';
  const calls = [], events = {}, observers = [];
  const elements = Array.from(html.matchAll(/data-i18n="([^"]+)"/g), ([, key]) => ({ dataset: { i18n: key }, textContent: '' }));
  const root = { lang: '', setAttribute(name, value) { this[name] = value; } };
  const host = { lang: options.hostLang || '', getAttribute(name) { return this[name] || ''; } };
  const context = {
    document: { getElementById: (id) => nodes[id], querySelectorAll: () => elements, documentElement: root },
    navigator: { languages: options.languages || ['en'], language: (options.languages || ['en'])[0] },
    MutationObserver: class {
      constructor(callback) { this.callback = callback; this.active = false; observers.push(this); }
      observe(element) { this.element = element; this.active = true; }
      disconnect() { this.active = false; }
    },
    window: {
      confirm() { throw new Error('No confirmation dialogs allowed'); },
      alert() { throw new Error('No alert dialogs allowed'); },
      prompt() { throw new Error('No prompt dialogs allowed'); },
      addEventListener(event, handler) { (events[event] ||= []).push(handler); },
      removeEventListener(event, handler) { events[event] = (events[event] || []).filter((fn) => fn !== handler); },
    },
    fetch: async (url, options) => { calls.push({ url, ...options }); return respond(url, options); },
    AbortController,
    console: new Proxy({}, { get() { throw new Error('No logging allowed'); } }),
  };
  for (const name of ['localStorage', 'sessionStorage', 'indexedDB']) {
    Object.defineProperty(context, name, { get() { throw new Error('No storage allowed'); } });
  }
  const parent = { document: { documentElement: host } };
  parent.parent = parent;
  if (options.crossOrigin) {
    Object.defineProperty(context.window, 'parent', { get() { throw new Error('cross-origin'); } });
  } else {
    context.window.parent = options.hostLang ? parent : context.window;
  }
  vm.runInNewContext(translations, context);
  vm.runInNewContext(source, context);
  return {
    nodes, calls, elements, root,
    events: new Proxy({}, { get: (_, event) => () => { for (const handler of [...(events[event] || [])]) handler(); } }),
    setLanguage(value) { host.lang = value; for (const observer of observers) if (observer.active) observer.callback(); },
    submit: () => nodes['key-form'].listeners.submit({ preventDefault() {} }),
  };
}

test('userId-based login, region defaults US; secret only in POST body and cleared', async () => {
  const secret = ['synthetic', 'key'].join('-');
  const app = setup(() => ({ status: 201 }));
  app.nodes['api-key'].value = secret;
  await app.submit();
  assert.equal(app.calls.length, 1);
  const call = app.calls[0];
  assert.equal(call.url, '/v0/management/factory/login/key');
  assert.equal(call.method, 'POST');
  assert.deepEqual(JSON.parse(call.body), { api_key: secret, region: 'us' });
  assert.ok(!call.url.includes(secret));
  assert.equal(app.nodes['key-status'].textContent, 'Account saved.');
  assert.equal(app.nodes['api-key'].value, '');
});

test('only key and explicit region are sent without any dialog', async () => {
  const app = setup(() => ({ status: 201 }));
  app.nodes['api-key'].value = 'synthetic';
  app.nodes.region.value = 'eu';
  await app.submit();
  assert.deepEqual(JSON.parse(app.calls[0].body), { api_key: 'synthetic', region: 'eu' });
});

test('empty key does not request; errors are inline without HTTP codes or response bodies', async () => {
  const app = setup(() => { throw Error('must not fetch'); });
  await app.submit();
  assert.equal(app.calls.length, 0);
  const failed = setup(() => ({ status: 401, json() { throw Error('must not read errors'); } }));
  failed.nodes['api-key'].value = 'synthetic';
  await failed.submit();
  assert.match(failed.nodes['key-status'].textContent, /Check your API key or sign in to the panel again/);
  assert.doesNotMatch(failed.nodes['key-status'].textContent, /HTTP|401/);
});

test('pagehide aborts pending request, clears key, late result cannot update page', async () => {
  let resolve;
  const app = setup(() => new Promise((done) => { resolve = done; }));
  app.nodes['api-key'].value = 'synthetic';
  const pending = app.submit();
  app.events.pagehide();
  assert.ok(app.calls[0].signal.aborted);
  assert.equal(app.nodes['api-key'].value, '');
  resolve({ status: 201 });
  await pending;
  assert.notEqual(app.nodes['key-status'].dataset.tone, 'success');
});

test('all supported languages translate fields, progress and successful results', async () => {
  for (const [lang, button, saved, region] of [
    ['zh-CN', '验证并添加', '账号已保存。', '区域'],
    ['zh-Hant', '驗證並新增', '帳號已儲存。', '地區'],
    ['en', 'Verify and add', 'Account saved.', 'Region'],
    ['ms', 'Sahkan dan tambah', 'Akaun disimpan.', 'Rantau'],
  ]) {
    let resolve;
    const app = setup(() => new Promise((done) => { resolve = done; }), { hostLang: lang, languages: ['en'] });
    assert.equal(app.nodes['key-submit'].textContent, button);
    assert.equal(app.elements.find((node) => node.dataset.i18n === 'region').textContent, region);
    assert.ok(app.elements.every((node) => node.textContent && node.textContent !== node.dataset.i18n));
    app.nodes['api-key'].value = 'synthetic';
    const pending = app.submit();
    assert.equal(app.nodes['key-submit'].disabled, true);
    assert.notEqual(app.nodes['key-submit'].textContent, button);
    await app.submit();
    assert.equal(app.calls.length, 1);
    resolve({ status: 201 });
    await pending;
    assert.equal(app.nodes['key-status'].textContent, saved);
    assert.equal(app.nodes['key-submit'].textContent, button);
    assert.equal(app.nodes['key-submit'].disabled, false);
  }
});

test('host language changes translate pending and completed messages without changing inputs', async () => {
  let resolve;
  const app = setup(() => new Promise((done) => { resolve = done; }), { hostLang: 'zh-CN' });
  app.nodes['api-key'].value = 'synthetic';
  app.nodes.region.value = 'eu';
  const pending = app.submit();
  app.setLanguage('en-US');
  assert.equal(app.root.lang, 'en');
  assert.equal(app.nodes['key-status'].textContent, 'Verifying your API key…');
  assert.equal(app.nodes['key-submit'].textContent, 'Verifying…');
  assert.equal(app.nodes['api-key'].value, 'synthetic');
  assert.equal(app.nodes.region.value, 'eu');
  resolve({ status: 201 });
  await pending;
  app.setLanguage('zh-TW');
  assert.equal(app.root.lang, 'zh-Hant');
  assert.equal(app.nodes['key-status'].textContent, '帳號已儲存。');
  app.events.pagehide();
  app.setLanguage('ms');
  assert.equal(app.root.lang, 'zh-Hant');
  app.events.pageshow();
  assert.equal(app.root.lang, 'ms');
  assert.equal(app.nodes['key-status'].textContent, 'Akaun disimpan.');
});

test('standalone and cross-origin pages use browser language with safe fallback', () => {
  for (const [languages, want] of [
    [['zh-HK'], 'zh-Hant'], [['zh-SG'], 'zh'], [['ms-MY'], 'ms'], [['en-GB'], 'en'], [['fr-FR'], 'en'],
  ]) {
    const app = setup(() => ({ status: 201 }), { languages, crossOrigin: true });
    assert.equal(app.root.lang, want);
  }
});

test('inline errors and validation use the selected language without sensitive bodies', async () => {
  for (const lang of ['zh', 'zh-Hant', 'en', 'ms']) {
    for (const code of [400, 401, 403, 409, 422, 429, 500]) {
      const app = setup(() => ({ status: code, json() { throw new Error('must not read upstream bodies'); } }), { hostLang: lang });
      app.nodes['api-key'].value = 'synthetic';
      await app.submit();
      assert.equal(app.nodes['key-status'].dataset.tone, 'error');
      assert.ok(app.nodes['key-status'].textContent);
      assert.doesNotMatch(app.nodes['key-status'].textContent, /HTTP|synthetic/);
    }
  }
  const app = setup(() => { throw new Error('must not fetch'); }, { hostLang: 'en' });
  app.nodes['api-key'].listeners.invalid();
  assert.equal(app.nodes['api-key'].validationMessage, 'Enter a valid API key.');
  app.nodes['api-key'].listeners.input();
  assert.equal(app.nodes['api-key'].validationMessage, '');
  await app.submit();
  assert.equal(app.nodes['key-status'].textContent, 'Enter a valid API key.');
});

test('only key and region fields, no email, OAuth or storage', () => {
  assert.doesNotMatch(source, /oauth\/|setTimeout|localStorage|sessionStorage/);
  assert.doesNotMatch(html, /account-tab|account-panel/);
  assert.doesNotMatch(html, /id="email"|邮箱|<details|<summary|自动识别|value=""/);
  assert.doesNotMatch(source, /getElementById\('email'\)|email:/);
  assert.doesNotMatch(source, /\b(?:confirm|alert|prompt)\s*\(/);
  assert.doesNotMatch(html, /用户 ID|凭据|UUID|JSON|HTTP/);
  assert.match(html, /Adding the same account again updates its API key/);
  assert.match(html, /id="region"[^>]*required/);
  assert.match(html, /id="api-key"[^>]*required/);
});
