// A small hash router: #/path?query

function parse() {
  const h = location.hash.replace(/^#/, '') || '/search';
  const [path, query = ''] = h.split('?');
  return { path, parts: path.split('/').filter(Boolean), query: new URLSearchParams(query) };
}

export const route = $state(parse());

window.addEventListener('hashchange', () => {
  Object.assign(route, parse());
});

export function go(path, params) {
  let h = '#' + path;
  if (params) {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '' && v !== null) q.set(k, v);
    const s = q.toString();
    if (s) h += '?' + s;
  }
  location.hash = h;
}

// replace changes the URL without a new history entry.
export function replace(path, params) {
  let h = '#' + path;
  const q = new URLSearchParams(params || {}).toString();
  if (q) h += '?' + q;
  history.replaceState(null, '', h);
  Object.assign(route, parse());
}
