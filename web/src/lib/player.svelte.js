import { api } from './api.js';

// State of the video player window.
export const player = $state({
  open: false,
  title: '',
  src: '',
  ext: '',
  local: false,
  busy: null, // downloads that block the stream
  pending: null,
  error: '',
});

function fileName(title, ext) {
  const safe = (title || 'video').replace(/[\\/:*?"<>|#%]+/g, ' ').replace(/\s+/g, ' ').trim() || 'video';
  return encodeURIComponent(safe) + '.' + (ext || 'mp4');
}

// playProvider streams a movie or an episode from the provider through the
// server. item: { pid, kind: 'movie'|'episode', id, sid, ext, title }
export async function playProvider(item, preempt = false) {
  Object.assign(player, { open: true, title: item.title, ext: item.ext || '', local: false, src: '', busy: null, error: '', pending: item });
  try {
    await api.post('/api/stream/reserve', { provider_id: Number(item.pid), kind: item.kind, id: item.id, preempt });
  } catch (e) {
    if (e.data?.busy) {
      player.busy = e.data.busy;
      return;
    }
    player.error = e.message;
    return;
  }
  const base =
    item.kind === 'movie'
      ? `/api/stream/${item.pid}/movie/${encodeURIComponent(item.id)}/`
      : `/api/stream/${item.pid}/episode/${encodeURIComponent(item.sid)}/${encodeURIComponent(item.id)}/`;
  player.busy = null;
  player.src = base + fileName(item.title, item.ext) + '?preempt=1';
}

// playLocal plays a file from the library folders.
export function playLocal(path, title) {
  const name = path.split('/').pop();
  const ext = name.includes('.') ? name.split('.').pop() : '';
  Object.assign(player, {
    open: true,
    title,
    ext,
    local: true,
    busy: null,
    error: '',
    pending: null,
    src: `/api/local/${encodeURIComponent(name)}?path=${encodeURIComponent(path)}`,
  });
}

export function closePlayer() {
  Object.assign(player, { open: false, src: '', busy: null, pending: null, error: '' });
}
