(() => {
  'use strict';

  const form = document.getElementById('key-form');
  const keyInput = document.getElementById('api-key');
  const region = document.getElementById('region');
  const submit = document.getElementById('key-submit');
  const status = document.getElementById('key-status');
  const i18n = window.factoryI18n;
  let request = null;
  let disposed = false;
  let statusKey = '';

  function render() {
    for (const node of document.querySelectorAll('[data-i18n]')) {
      node.textContent = i18n.t(node.dataset.i18n);
    }
    submit.textContent = i18n.t(request ? 'busy' : 'submit');
    status.textContent = statusKey ? i18n.t(statusKey) : '';
    document.title = `Factory · ${i18n.t('title')}`;
    const keyInvalid = (statusKey === 'invalid' || keyInput.validationMessage) && !keyInput.value.trim();
    const regionInvalid = (statusKey === 'invalidRegion' || region.validationMessage) && !['us', 'eu'].includes(region.value);
    keyInput.setCustomValidity(keyInvalid ? i18n.t('invalid') : '');
    region.setCustomValidity(regionInvalid ? i18n.t('invalidRegion') : '');
  }

  function message(key, tone = '') {
    statusKey = key;
    status.dataset.tone = tone;
    render();
  }

  function httpError(code) {
    if (code === 400 || code === 422) return 'invalidRequest';
    if (code === 401 || code === 403) return 'unauthorized';
    if (code === 409) return 'regionMismatch';
    if (code === 429) return 'rateLimited';
    return 'failed';
  }

  keyInput.addEventListener('input', () => keyInput.setCustomValidity(''));
  region.addEventListener('change', () => region.setCustomValidity(''));
  for (const [node, key] of [[keyInput, 'invalid'], [region, 'invalidRegion']]) {
    node.addEventListener('invalid', () => node.setCustomValidity(i18n.t(key)));
  }
  i18n.subscribe(render);
  render();

  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    if (disposed || request) return;
    keyInput.setCustomValidity('');
    region.setCustomValidity('');
    if (!form.reportValidity()) return;
    const key = keyInput.value.trim();
    if (!key) {
      message('invalid', 'error');
      return;
    }
    if (!['us', 'eu'].includes(region.value)) {
      message('invalidRegion', 'error');
      return;
    }
    const controller = new AbortController();
    request = controller;
    submit.disabled = true;
    message('checking');
    try {
      const response = await fetch('/v0/management/factory/login/key', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ api_key: key, region: region.value }),
        signal: controller.signal,
        cache: 'no-store',
        credentials: 'same-origin',
        redirect: 'error',
      });
      if (disposed || request !== controller) return;
      if (response.status !== 201) {
        message(httpError(response.status), 'error');
        return;
      }
      // Never expose upstream bodies or persist the key in browser storage.
      keyInput.value = '';
      message('saved', 'success');
    } catch (error) {
      if (!disposed && request === controller && error.name !== 'AbortError') {
        message('network', 'error');
      }
    } finally {
      if (request === controller) {
        request = null;
        submit.disabled = false;
        render();
      }
    }
  });

  window.addEventListener('pagehide', () => {
    disposed = true;
    request?.abort();
    request = null;
    keyInput.value = '';
    submit.disabled = false;
    render();
  });
  window.addEventListener('pageshow', () => { disposed = false; render(); });
})();
