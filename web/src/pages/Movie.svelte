<script>
  import { api, qs } from '../lib/api.js';
  import { toast, refreshStatus } from '../lib/state.svelte.js';
  import Icon from '../components/Icon.svelte';
  import DetailHero from '../components/DetailHero.svelte';
  import { playProvider, playLocal } from '../lib/player.svelte.js';

  let { pid, id } = $props();
  let data = $state(null);
  let error = $state('');
  let busy = $state(false);

  async function load() {
    try {
      data = await api.get(`/api/movies/${encodeURIComponent(id)}` + qs({ provider: pid }));
    } catch (e) {
      error = e.message;
    }
  }
  load();

  async function download() {
    busy = true;
    try {
      const r = await api.post('/api/downloads', { provider_id: Number(pid), kind: 'movie', id });
      toast(r.added ? 'Movie added to the queue' : 'The movie is already in the queue', r.added ? 'ok' : 'info');
      await load();
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  const d = $derived(data?.detail);
  const qstatus = $derived(data?.queue_status);
  const subs = $derived((d?.info?.subtitles || []).filter((s) => s.forced));
</script>

{#if error}
  <div class="page empty"><h3>Could not load the movie</h3>{error}</div>
{:else if !d}
  <div class="page empty"><span class="spinner"></span></div>
{:else}
  <DetailHero item={d.item} info={d.info} kind="movie">
    {#if qstatus}
      <a class="btn" href="#/queue"><Icon name="clock" size={16} /> {qstatus === 'downloading' ? 'Downloading…' : qstatus === 'failed' ? 'Failed – see queue' : 'In the queue'}</a>
    {:else}
      <button class="btn primary" onclick={download} disabled={busy}>
        <Icon name="download" size={17} />
        {d.item.in_library === 'yes' ? 'Download again' : 'Download'}
      </button>
    {/if}
    <button class="btn" onclick={() => playProvider({ pid, kind: 'movie', id, ext: d.info.ext, title: d.item.title + (d.item.year ? ` (${d.item.year})` : '') })}>
      <Icon name="play" size={13} /> Play
    </button>
    {#if d.local_path}
      <button class="btn" onclick={() => playLocal(d.local_path, d.item.title)}><Icon name="library" size={15} /> Play from library</button>
    {/if}
    {#if subs.length}<span class="chip info">Forced subtitles: {subs.map((s) => s.lang).join(', ')}</span>{/if}
  </DetailHero>
  <div class="page">
    <div class="card target">
      <Icon name="folder" size={18} />
      <div>
        <div class="faint lbl">Saves to</div>
        <div class="mono">{d.path}</div>
      </div>
    </div>
    {#if d.info_error}<p class="faint">The provider did not return movie details: {d.info_error}</p>{/if}
  </div>
{/if}

<style>
  .target {
    display: flex;
    gap: 14px;
    align-items: center;
    padding: 14px 18px;
    color: var(--text-2);
    word-break: break-all;
  }
  .lbl {
    font-size: 12px;
    font-weight: 600;
    margin-bottom: 2px;
  }
</style>
