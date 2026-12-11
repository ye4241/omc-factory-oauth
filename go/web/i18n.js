(() => {
  'use strict';

  const messages = {
    zh: {
      title: '使用 API Key 登录', subtitle: '验证 Factory API Key 并添加账号。',
      key: 'API Key', hint: '同一账号重复添加时会更新 API Key。', region: '区域',
      us: '美国（US）', eu: '欧洲（EU）', submit: '验证并添加', busy: '正在验证…',
      checking: '正在验证 API Key…', saved: '账号已保存。', invalid: '请填写有效的 API Key。',
      invalidRegion: '请选择账号所属区域。', invalidRequest: '添加失败，请检查 API Key 和区域。',
      unauthorized: '添加失败，请检查 API Key 或重新登录管理面板。',
      regionMismatch: '账号区域与所选区域不符，请更换 US/EU 后重试。',
      rateLimited: '请求较多，请稍后重试。', failed: '添加失败，请稍后重试。',
      network: '连接失败，请检查网络后重试。',
    },
    'zh-Hant': {
      title: '使用 API Key 登入', subtitle: '驗證 Factory API Key 並新增帳號。',
      key: 'API Key', hint: '重複新增同一帳號時會更新 API Key。', region: '地區',
      us: '美國（US）', eu: '歐洲（EU）', submit: '驗證並新增', busy: '正在驗證…',
      checking: '正在驗證 API Key…', saved: '帳號已儲存。', invalid: '請填寫有效的 API Key。',
      invalidRegion: '請選擇帳號所屬地區。', invalidRequest: '新增失敗，請檢查 API Key 和地區。',
      unauthorized: '新增失敗，請檢查 API Key 或重新登入管理面板。',
      regionMismatch: '帳號地區與所選地區不符，請更換 US/EU 後重試。',
      rateLimited: '請求較多，請稍後重試。', failed: '新增失敗，請稍後重試。',
      network: '連線失敗，請檢查網路後重試。',
    },
    en: {
      title: 'Sign in with an API key', subtitle: 'Verify your Factory API key to add an account.',
      key: 'API Key', hint: 'Adding the same account again updates its API key.', region: 'Region',
      us: 'United States (US)', eu: 'Europe (EU)', submit: 'Verify and add', busy: 'Verifying…',
      checking: 'Verifying your API key…', saved: 'Account saved.', invalid: 'Enter a valid API key.',
      invalidRegion: 'Select your account region.', invalidRequest: 'Could not add the account. Check your API key and region.',
      unauthorized: 'Could not add the account. Check your API key or sign in to the panel again.',
      regionMismatch: 'The account region does not match. Switch between US and EU and try again.',
      rateLimited: 'Too many requests. Try again later.', failed: 'Could not add the account. Try again later.',
      network: 'Connection failed. Check your network and try again.',
    },
    ms: {
      title: 'Log masuk dengan API Key', subtitle: 'Sahkan API Key Factory anda untuk menambah akaun.',
      key: 'API Key', hint: 'Menambah akaun yang sama sekali lagi akan mengemas kini API Key.', region: 'Rantau',
      us: 'Amerika Syarikat (US)', eu: 'Eropah (EU)', submit: 'Sahkan dan tambah', busy: 'Sedang mengesahkan…',
      checking: 'Sedang mengesahkan API Key…', saved: 'Akaun disimpan.', invalid: 'Masukkan API Key yang sah.',
      invalidRegion: 'Pilih rantau akaun anda.', invalidRequest: 'Akaun tidak dapat ditambah. Semak API Key dan rantau anda.',
      unauthorized: 'Akaun tidak dapat ditambah. Semak API Key atau log masuk semula ke panel.',
      regionMismatch: 'Rantau akaun tidak sepadan. Tukar antara US dan EU dan cuba lagi.',
      rateLimited: 'Terlalu banyak permintaan. Cuba lagi kemudian.', failed: 'Akaun tidak dapat ditambah. Cuba lagi kemudian.',
      network: 'Sambungan gagal. Semak rangkaian anda dan cuba lagi.',
    },
  };
  const root = document.documentElement;
  const ancestors = [];
  const listeners = new Set();
  let locale = 'en';
  const frame = window;
  let observing = false;
  const observers = [];

  try {
    if (frame.parent !== frame) {
      ancestors.push(frame.parent.document.documentElement);
    }
  } catch { /* Cross-origin pages use browser language without reading parent state. */ }

  function normalize(value) {
    const tag = String(value || '').trim().replaceAll('_', '-').toLowerCase();
    if (tag === 'zh-hant' || /^zh-(hant(?:-|$)|tw(?:-|$)|hk(?:-|$)|mo(?:-|$))/.test(tag)) return 'zh-Hant';
    if (tag === 'zh' || tag.startsWith('zh-')) return 'zh';
    if (tag === 'en' || tag.startsWith('en-')) return 'en';
    if (tag === 'ms' || tag.startsWith('ms-')) return 'ms';
    return null;
  }

  function syncLanguage() {
    const host = [...ancestors].reverse().map((element) => normalize(element.getAttribute('lang'))).find(Boolean);
    const browser = [...(navigator.languages || []), navigator.language].map(normalize).find(Boolean);
    const next = host || browser || 'en';
    root.setAttribute('lang', next);
    if (locale === next) return;
    locale = next;
    for (const listener of listeners) listener();
  }

  function start() {
    if (observing) return;
    observing = true;
    for (const ancestor of ancestors) {
      const observer = new MutationObserver(syncLanguage);
      observer.observe(ancestor, { attributes: true, attributeFilter: ['lang'] });
      observers.push(observer);
    }
    window.addEventListener('languagechange', syncLanguage);
    syncLanguage();
  }

  window.factoryI18n = Object.freeze({
    t: (key) => messages[locale][key] || messages.en[key] || key,
    subscribe(listener) { listeners.add(listener); return () => listeners.delete(listener); },
  });
  window.addEventListener('pagehide', () => {
    for (const observer of observers) observer.disconnect();
    observers.length = 0;
    window.removeEventListener('languagechange', syncLanguage);
    observing = false;
  });
  window.addEventListener('pageshow', start);
  start();
})();
