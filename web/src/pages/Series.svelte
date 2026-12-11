<script>
  import { SvelteSet } from 'svelte/reactivity';
  import { api, qs, img, pad } from '../lib/api.js';
  import { toast, refreshStatus } from '../lib/state.svelte.js';
  import Icon from '../components/Icon.svelte';
  import DetailHero from '../components/DetailHero.svelte';
  import { playProvider, playLocal } from '../lib/player.svelte.js';

  let { pid, id } = $props();
  let data = $state(null);
  let error = $state('');
  let busy = $state(false);
  let open = $state({});
  const selected = new SvelteSet();

  async function load() {
    try {
      data = await api.get(`/api/series/${encodeURIComponent(id)}` + qs({ provider: pid }));
      if (Object.keys(open).length === 0) {
        // Open the first season that is not complete on disk.
        const seasons = data.detail.info.seasons;
        const first = seasons.find((s) => s.episodes.some((e) => !onDisk(e))) || seasons[0];
        if (first) open = { [first.number]: true };
      }
    } catch (e) {
      error = e.message;
    }
  }
  load();

  const d = $derived(data?.detail);
  const seasons = $derived(d?.info?.seasons || []);
  const qmap = $derived(data?.queue_status || {});
  const diskPath = (e) => data?.detail?.on_disk?.[`${e.season}/${e.episode}`] || '';
  const onDisk = (e) => !!diskPath(e);

  function play(ev, e) {
    ev.preventDefault();
    ev.stopPropagation();
    const title = `${d.item.title} S${pad(e.season)}E${pad(e.episode)}`;
    if (onDisk(e)) playLocal(diskPath(e), title);
    else playProvider({ pid, kind: 'episode', id: e.id, sid: id, ext: e.ext, title });
  }
  const available = (e) => !qmap[e.id] && !onDisk(e);

  function seasonState(s) {
    const ids = s.episodes.filter(available).map((e) => e.id);
    const n = ids.filter((x) => selected.has(x)).length;
    return { all: ids.length > 0 && n === ids.length, some: n > 0 && n < ids.length, n, total: ids.length };
  }
  function toggleSeason(s) {
    const st = seasonState(s);
    for (const e of s.episodes.filter(available)) {
      if (st.all) selected.delete(e.id);
      else selected.add(e.id);
    }
  }
  function toggle(e) {
    if (selected.has(e.id)) selected.delete(e.id);
    else selected.add(e.id);
  }
  function selectMissing() {
    selected.clear();
    for (const s of seasons) for (const e of s.episodes) if (available(e)) selected.add(e.id);
  }

  async function download() {
    busy = true;
    try {
      const r = await api.post('/api/downloads', {
        provider_id: Number(pid),
        kind: 'series',
        id,
        episode_ids: [...selected],
      });
      toast(`${r.added} episode${r.added === 1 ? '' : 's'} added to the queue${r.skipped ? `, ${r.skipped} already queued` : ''}`, 'ok');
      selected.clear();
      await load();
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      busy = false;
    }
  }

  const totalEps = $derived(seasons.reduce((a, s) => a + s.episodes.length, 0));
  const diskEps = $derived(seasons.reduce((a, s) => a + s.episodes.filter(onDisk).length, 0));
</script>

{#if error}
  <div class="page empty"><h3>Could not load the series</h3>{error}</div>
{:else if !d}
  <div class="page empty"><span class="spinner"></span></div>
{:else}
  <DetailHero item={d.item} info={d.info} kind="series">
    <span class="chip">{seasons.length} season{seasons.length === 1 ? '' : 's'} · {totalEps} episodes</span>
    {#if diskEps}<span class="chip ok">{diskEps} on disk</span>{/if}
    <button class="btn" onclick={selectMissing}><Icon name="check" size={16} /> Select all missing</button>
  </DetailHero>

  <div class="page">
    <div class="faint folder"><Icon name="folder" size={15} /> <span class="mono">{d.folder}</span></div>
    {#if !seasons.length}<div class="empty"><h3>No episodes</h3>The provider lists no episodes for this series.</div>{/if}

    {#each seasons as s (s.number)}
      {@const st = seasonState(s)}
      <section class="season card">
        <header>
          <input
            type="checkbox"
            checked={st.all}
            indeterminate={st.some}
            disabled={!st.total}
            onchange={() => toggleSeason(s)}
            title="Select the whole season"
          />
          <button class="sh" onclick={() => (open[s.number] = !open[s.number])}>
            <h3>{s.number === 0 ? 'Specials' : `Season ${s.number}`}</h3>
            <span class="faint">{s.episodes.length} episodes</span>
            {#if s.episodes.every(onDisk)}<span class="chip ok">Complete</span>
            {:else if s.episodes.some(onDisk)}<span class="chip warn">{s.episodes.filter(onDisk).length} on disk</span>{/if}
            {#if st.n}<span class="chip accent">{st.n} selected</span>{/if}
            <span class="chev" class:open={open[s.number]}><Icon name="chevron" size={18} /></span>
          </button>
        </header>
        {#if open[s.number]}
          <div class="eps">
            {#each s.episodes as e (e.id)}
              {@const q = qmap[e.id]}
              <label class="ep" class:sel={selected.has(e.id)} class:dim={!available(e)}>
                <input type="checkbox" checked={selected.has(e.id)} disabled={!available(e)} onchange={() => toggle(e)} />
                <span class="num mono">S{pad(e.season)}E{pad(e.episode)}</span>
                {#if e.image}<img class="thumb" src={img(e.image)} alt="" loading="lazy" onerror={(ev) => (ev.currentTarget.style.display = 'none')} />{/if}
                <span class="et">
                  <span class="title">{e.title}</span>
                  {#if e.plot}<span class="plot faint">{e.plot}</span>{/if}
                </span>
                <span class="tags">
                  {#if e.duration}<span class="faint small">{e.duration}</span>{/if}
                  {#if e.subtitles?.some((x) => x.forced)}<span class="chip info">Forced subs</span>{/if}
                  {#if onDisk(e)}<span class="chip ok"><Icon name="check" size={12} stroke={3} /> On disk</span>{/if}
                  <button class="btn ghost icon playbtn" title={onDisk(e) ? 'Play from library' : 'Play (stream via server)'} onclick={(ev) => play(ev, e)}>
                    <Icon name="play" size={13} />
                  </button>
                  {#if q === 'downloading'}<span class="chip info">Downloading</span>
                  {:else if q === 'failed'}<span class="chip err">Failed</span>
                  {:else if q}<span class="chip">Queued</span>{/if}
                </span>
              </label>
            {/each}
          </div>
        {/if}
      </section>
    {/each}
  </div>

  {#if selected.size}
    <div class="bar">
      <div class="bar-inner card">
        <span><b>{selected.size}</b> episode{selected.size === 1 ? '' : 's'} selected</span>
        <button class="btn ghost" onclick={() => selected.clear()}>Clear</button>
        <button class="btn primary" onclick={download} disabled={busy}><Icon name="download" size={17} /> Download</button>
      </div>
    </div>
  {/if}
{/if}

<style>
  .folder {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 16px;
    word-break: break-all;
  }
  .season {
    margin-bottom: 14px;
    overflow: hidden;
  }
  .season header {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 0 0 0 18px;
  }
  .sh {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 12px;
    border: 0;
    background: transparent;
    padding: 16px 18px 16px 0;
    cursor: pointer;
    text-align: left;
    flex-wrap: wrap;
  }
  .sh h3 {
    font-size: 17px;
  }
  .chev {
    margin-left: auto;
    color: var(--text-3);
    transition: transform 0.15s;
  }
  .chev.open {
    transform: rotate(90deg);
  }
  .eps {
    border-top: 1px solid var(--border);
  }
  .ep {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 10px 18px;
    border-bottom: 1px solid rgba(40, 48, 68, 0.5);
    cursor: pointer;
    transition: background 0.12s;
  }
  .ep:last-child {
    border-bottom: 0;
  }
  .ep:hover {
    background: var(--surface-2);
  }
  .ep.sel {
    background: rgba(255, 106, 77, 0.08);
  }
  .ep.dim {
    cursor: default;
  }
  .num {
    color: var(--text-2);
    flex: none;
    width: 62px;
  }
  .thumb {
    width: 96px;
    aspect-ratio: 16/9;
    object-fit: cover;
    border-radius: 6px;
    flex: none;
    background: var(--surface-2);
  }
  .et {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .title {
    font-weight: 600;
    font-size: 14px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .plot {
    font-size: 12.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tags {
    display: flex;
    gap: 6px;
    align-items: center;
    flex: none;
  }
  .small {
    font-size: 12px;
  }
  .playbtn {
    width: 30px;
    height: 30px;
    color: var(--text-2);
  }
  .playbtn:hover {
    color: var(--accent);
  }
  .bar {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 18px;
    display: flex;
    justify-content: center;
    z-index: 40;
    pointer-events: none;
  }
  .bar-inner {
    pointer-events: auto;
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 10px 12px 10px 20px;
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.55);
    background: var(--surface-2);
    animation: up 0.18s ease-out;
  }
  @keyframes up {
    from {
      transform: translateY(16px);
      opacity: 0;
    }
  }
  @media (max-width: 700px) {
    .thumb,
    .plot {
      display: none;
    }
    .ep {
      gap: 10px;
      padding: 10px 12px;
    }
    .tags .small {
      display: none;
    }
  }
</style>
