import { api } from './api.js';

// Shared app state: the status poll and toast messages.
export const app = $state({
  status: null,
  providers: [],
  active: null,
  toasts: [],
  searchQuery: '',
});

let toastId = 0;
export function toast(text, kind = 'info') {
  const id = ++toastId;
  app.toasts.push({ id, text, kind });
  setTimeout(() => {
    app.toasts = app.toasts.filter((t) => t.id !== id);
  }, kind === 'error' ? 7000 : 3500);
}

export async function refreshStatus() {
  try {
    const s = await api.get('/api/status');
    app.status = s;
    app.providers = s.providers;
    app.active = s.providers.find((p) => p.active) || null;
  } catch (e) {
    // The status poll runs again later.
  }
}

let timer;
export function startPolling() {
  refreshStatus();
  clearInterval(timer);
  timer = setInterval(refreshStatus, 3000);
}

export async function activate(id) {
  await api.post(`/api/providers/${id}/activate`);
  await refreshStatus();
}
