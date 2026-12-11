(() => {
  'use strict';

  // Adapted from candy-eval's MIT bridge; read appearance only, never accounts or storage.
  const root = document.documentElement;
  const tokens = [
    'bg', 'surface', 'elevated', 'fg', 'fg-2', 'muted', 'border', 'border-soft',
    'hover', 'accent', 'accent-hover', 'accent-on', 'success', 'danger',
    'font-ui', 'font-mono', 'radius-md', 'radius-control', 'radius-surface',
  ];
  const ancestors = [];
  let frame = window;
  try {
    while (frame.parent !== frame && ancestors.length < 8) {
      frame = frame.parent;
      ancestors.push(frame.document.documentElement);
    }
  } catch {
    // Never cross origins; standalone pages follow the system theme.
  }
  const media = matchMedia('(prefers-color-scheme: dark)');
  const observers = [];

  function syncTheme() {
    const shell = ancestors.find((element) =>
      ['light', 'dark'].includes(element.getAttribute('data-theme')));
    const host = ancestors.find((element) => {
      const style = element.ownerDocument.defaultView.getComputedStyle(element);
      return style.getPropertyValue('--fg').trim() && style.getPropertyValue('--font-ui').trim();
    });
    const theme = shell?.getAttribute('data-theme') || (media.matches ? 'dark' : 'light');
    root.setAttribute('data-theme', theme);
    root.style.colorScheme = theme;
    const style = host?.ownerDocument.defaultView.getComputedStyle(host);
    for (const token of tokens) {
      const value = style?.getPropertyValue('--' + token).trim();
      if (value) root.style.setProperty('--' + token, value);
      else root.style.removeProperty('--' + token);
    }
    // Reuse same-origin loaded fonts without additional network requests.
    host?.ownerDocument.fonts?.forEach((face) => {
      try { document.fonts.add(face); } catch { /* Fall back to CSS fonts when sharing is unsupported. */ }
    });
  }

  for (const ancestor of ancestors) {
    const observer = new MutationObserver(syncTheme);
    observer.observe(ancestor, {
      attributes: true,
      attributeFilter: ['data-theme', 'data-theme-mode', 'style', 'class'],
    });
    observers.push(observer);
  }
  media.addEventListener('change', syncTheme);
  window.addEventListener('pagehide', () => {
    for (const observer of observers) observer.disconnect();
    media.removeEventListener('change', syncTheme);
  }, { once: true });
  syncTheme();
})();
