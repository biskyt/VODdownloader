<script>
  import { onMount } from 'svelte';
  import { api, img, bytes, duration, pad, ago } from '../lib/api.js';
  import { app, toast, refreshStatus } from '../lib/state.svelte.js';
  import Icon from '../components/Icon.svelte';

  let tab = $state('active');
  let list = $state([]);
  let loaded = $state(false);

  async function load() {
    try {
      list = await api.get('/api/downloads?filter=' + (tab === 'active' ? 'active' : 'history'));
      loaded = true;
    } catch (e) {
      toast(e.message, 'error');
    }
  }
  onMount(() => {
    const t = setInterval(load, 1500);
    return () => clearInterval(t);
  });
  $effect(() => {
    tab;
    loaded = false;
    load();
  });

  async function act(d, action) {
    try {
      await api.post(`/api/downloads/${d.id}/${action}`);
      await load();
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    }
  }
  async function bulk(action) {
    try {
      await api.post(`/api/downloads/bulk/${action}`);
      await load();
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  const name = (d) => (d.kind === 'episode' ? d.series_name : d.title + (d.year ? ` (${d.year})` : ''));
  const sub = (d) => (d.kind === 'episode' ? `S${pad(d.season)}E${pad(d.episode)} · ${d.title}` : 'Movie');
  const pct = (d) => (d.bytes_total > 0 ? Math.min(100, (d.bytes_done / d.bytes_total) * 100) : 0);
  const eta = (d) => (d.speed > 0 && d.bytes_total > 0 ? duration((d.bytes_total - d.bytes_done) / d.speed) : '');

  const counts = $derived(app.status?.queue || {});
  const failed = $derived(list.filter((d) => d.status === 'failed').length);
</script>

<div class="page">
  <div class="head">
    <div>
      <h1>Download queue</h1>
      <div class="faint">
        {counts.downloading || 0} downloading · {counts.queued || 0} queued{#if counts.failed} · <span class="err">{counts.failed} failed</span>{/if}
        {#if app.status?.speed > 0}· {bytes(app.status.speed)}/s{/if}
      </div>
    </div>
    <div class="actions">
      {#if tab === 'active'}
        {#if failed}<button class="btn" onclick={() => bulk('retry_failed')}><Icon name="retry" size={16} /> Retry failed</button>{/if}
        {#if app.status?.paused}
          <button class="btn primary" onclick={() => bulk('resume_all')}><Icon name="play" size={14} /> Resume queue</button>
        {:else}
          <button class="btn" onclick={() => bulk('pause_all')}><Icon name="pause" size={16} /> Pause queue</button>
        {/if}
      {:else}
        <button class="btn" onclick={() => bulk('clear_history')} disabled={!list.length}><Icon name="trash" size={16} /> Clear history</button>
      {/if}
    </div>
  </div>

  <div class="tabs">
    <button class:on={tab === 'active'} onclick={() => (tab = 'active')}>Active</button>
    <button class:on={tab === 'history'} onclick={() => (tab = 'history')}>History</button>
  </div>

  {#if app.status?.paused && tab === 'active'}
    <div class="notice"><Icon name="pause" size={16} /> The queue is paused. No new downloads start.</div>
  {/if}

  {#if loaded && !list.length}
    <div class="empty">
      <h3>{tab === 'active' ? 'Nothing in the queue' : 'No history'}</h3>
      {#if tab === 'active'}Search for a movie or series and click Download.{/if}
    </div>
  {/if}

  <div class="list">
    {#each list as d (d.id)}
      <div class="row card status-{d.status}">
        <div class="thumb">{#if d.poster}<img src={img(d.poster)} alt="" loading="lazy" onerror={(e) => (e.currentTarget.style.display = 'none')} />{/if}</div>
        <div class="main">
          <div class="line1">
            <span class="nm">{name(d)}</span>
            <span class="chip st-{d.status}">{d.status}</span>
            {#if d.provider}<span class="faint small">{d.provider}</span>{/if}
          </div>
          <div class="muted small">{sub(d)}</div>
          {#if d.status === 'downloading' || (d.status !== 'done' && d.bytes_done > 0 && tab === 'active')}
            <div class="bar"><div class="fill" style="width:{pct(d)}%"></div></div>
            <div class="faint small nums">
              {bytes(d.bytes_done)} / {bytes(d.bytes_total)}
              {#if d.bytes_total > 0}· {pct(d).toFixed(1)}%{/if}
              {#if d.status === 'downloading' && d.speed}· {bytes(d.speed)}/s{/if}
              {#if eta(d) && d.status === 'downloading'}· {eta(d)} left{/if}
            </div>
          {/if}
          {#if d.error}<div class="error small">{d.error}</div>{/if}
          {#if tab === 'history'}<div class="faint small mono path">{d.dest_path}</div>{/if}
        </div>
        <div class="btns">
          {#if tab === 'active'}
            {#if d.status === 'queued' || d.status === 'downloading'}
              <button class="btn ghost icon" title="Move to the top" onclick={() => act(d, 'top')}><Icon name="up" size={16} /></button>
              <button class="btn ghost icon" title="Pause" onclick={() => act(d, 'pause')}><Icon name="pause" size={16} /></button>
            {/if}
            {#if d.status === 'paused'}
              <button class="btn ghost icon" title="Resume" onclick={() => act(d, 'resume')}><Icon name="play" size={14} /></button>
            {/if}
            {#if d.status === 'failed'}
              <button class="btn ghost icon" title="Retry" onclick={() => act(d, 'retry')}><Icon name="retry" size={16} /></button>
            {/if}
            <button class="btn ghost icon danger" title="Cancel and remove" onclick={() => act(d, 'remove')}><Icon name="x" size={16} /></button>
          {:else}
            <span class="faint small">{ago(d.finished_at)}</span>
            {#if d.status === 'cancelled'}
              <button class="btn ghost icon" title="Queue again" onclick={() => act(d, 'retry')}><Icon name="retry" size={16} /></button>
            {/if}
            <button class="btn ghost icon" title="Remove from history" onclick={() => act(d, 'remove')}><Icon name="trash" size={16} /></button>
          {/if}
        </div>
      </div>
    {/each}
  </div>
</div>

<style>
  .head {
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
    gap: 16px;
    flex-wrap: wrap;
  }
  h1 {
    font-size: 26px;
    margin-bottom: 4px;
  }
  .actions {
    display: flex;
    gap: 10px;
  }
  .err {
    color: var(--err);
  }
  .tabs {
    display: flex;
    gap: 4px;
    margin: 20px 0 14px;
    border-bottom: 1px solid var(--border);
  }
  .tabs button {
    border: 0;
    background: transparent;
    padding: 10px 16px;
    cursor: pointer;
    font-weight: 650;
    color: var(--text-2);
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
  }
  .tabs button.on {
    color: var(--text);
    border-bottom-color: var(--accent);
  }
  .notice {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 14px;
    border-radius: 10px;
    background: rgba(245, 181, 70, 0.12);
    color: var(--warn);
    margin-bottom: 14px;
    font-weight: 550;
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .row {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 10px 12px;
  }
  .row.status-downloading {
    border-color: rgba(90, 169, 255, 0.4);
  }
  .row.status-failed {
    border-color: rgba(255, 93, 108, 0.4);
  }
  .thumb {
    width: 46px;
    height: 69px;
    border-radius: 6px;
    overflow: hidden;
    background: var(--surface-2);
    flex: none;
  }
  .thumb img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .main {
    flex: 1;
    min-width: 0;
  }
  .line1 {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .nm {
    font-weight: 650;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .small {
    font-size: 12.5px;
  }
  .bar {
    height: 6px;
    border-radius: 6px;
    background: var(--surface-3);
    overflow: hidden;
    margin: 7px 0 4px;
    max-width: 640px;
  }
  .fill {
    height: 100%;
    background: var(--accent-grad);
    border-radius: 6px;
    transition: width 0.6s ease;
  }
  .nums {
    font-variant-numeric: tabular-nums;
  }
  .error {
    color: var(--err);
    margin-top: 3px;
    word-break: break-word;
  }
  .path {
    word-break: break-all;
    margin-top: 2px;
  }
  .btns {
    display: flex;
    gap: 2px;
    align-items: center;
    flex: none;
  }
  .chip.st-downloading {
    background: rgba(90, 169, 255, 0.15);
    color: var(--info);
  }
  .chip.st-failed {
    background: rgba(255, 93, 108, 0.15);
    color: var(--err);
  }
  .chip.st-done {
    background: rgba(62, 207, 142, 0.15);
    color: var(--ok);
  }
  .chip.st-paused,
  .chip.st-skipped {
    background: rgba(245, 181, 70, 0.15);
    color: var(--warn);
  }
</style>
