<script>
  import { onMount } from 'svelte';
  import { api, qs } from '../lib/api.js';
  import { route, replace } from '../lib/router.svelte.js';
  import { app } from '../lib/state.svelte.js';
  import Icon from '../components/Icon.svelte';
  import PosterGrid from '../components/PosterGrid.svelte';

  let q = $state(route.query.get('q') || app.searchQuery || '');
  let res = $state(null);
  let loading = $state(false);
  let error = $state('');
  let filter = $state('all');
  let catFilter = $state('');
  let input;
  let seq = 0;
  let timer;

  const pid = $derived(app.active?.id);

  async function run(text) {
    const my = ++seq;
    app.searchQuery = text;
    replace('/search', text ? { q: text } : {});
    if (text.trim().length < 2) {
      res = null;
      loading = false;
      return;
    }
    loading = true;
    error = '';
    try {
      const r = await api.get('/api/search' + qs({ q: text, provider: pid }));
      if (my === seq) {
        res = r;
        catFilter = '';
      }
    } catch (e) {
      if (my === seq) error = e.message;
    } finally {
      if (my === seq) loading = false;
    }
  }

  function onInput() {
    clearTimeout(timer);
    timer = setTimeout(() => run(q), 180);
  }

  onMount(() => {
    input?.focus();
    if (q) run(q);
  });

  // Search again when the provider changes.
  let lastPid;
  $effect(() => {
    if (pid && lastPid && pid !== lastPid && q) run(q);
    lastPid = pid;
  });

  const categories = $derived.by(() => {
    if (!res) return [];
    const m = new Map();
    for (const it of [...res.movies, ...res.series]) m.set(it.category, (m.get(it.category) || 0) + 1);
    return [...m.entries()].sort((a, b) => b[1] - a[1]);
  });
  const movies = $derived(res ? res.movies.filter((i) => !catFilter || i.category === catFilter) : []);
  const series = $derived(res ? res.series.filter((i) => !catFilter || i.category === catFilter) : []);
</script>

<div class="page">
  <div class="hero" class:compact={!!res}>
    {#if !res}
      <h1>Find something to download</h1>
      <p class="muted">Search all movies and series of <b>{app.active?.name || 'your provider'}</b>.</p>
    {/if}
    <div class="searchbox">
      <Icon name="search" size={20} />
      <input
        bind:this={input}
        bind:value={q}
        oninput={onInput}
        onkeydown={(e) => e.key === 'Enter' && (clearTimeout(timer), run(q))}
        placeholder="Search movies and series…"
        autocomplete="off"
        spellcheck="false"
        type="search"
      />
      {#if loading}<span class="spinner"></span>{/if}
    </div>
  </div>

  {#if error}
    <div class="empty"><h3>Search failed</h3>{error}</div>
  {:else if res}
    <div class="toolbar">
      <div class="seg">
        <button class:on={filter === 'all'} onclick={() => (filter = 'all')}>All <span>{movies.length + series.length}</span></button>
        <button class:on={filter === 'movies'} onclick={() => (filter = 'movies')}>Movies <span>{movies.length}</span></button>
        <button class:on={filter === 'series'} onclick={() => (filter = 'series')}>Series <span>{series.length}</span></button>
      </div>
      {#if categories.length > 1}
        <select class="input catsel" bind:value={catFilter}>
          <option value="">All categories ({categories.length})</option>
          {#each categories as [c, n]}<option value={c}>{c} ({n})</option>{/each}
        </select>
      {/if}
      <span class="faint took">{res.took_ms} ms</span>
    </div>

    {#if movies.length + series.length === 0}
      <div class="empty"><h3>No results</h3>Nothing matches “{res.query}”.</div>
    {/if}

    {#if filter !== 'series' && movies.length}
      <div class="section-title"><Icon name="film" /><h2>Movies</h2><span class="count">{movies.length}</span></div>
      <PosterGrid items={movies} />
    {/if}
    {#if filter !== 'movies' && series.length}
      <div class="section-title"><Icon name="tv" /><h2>Series</h2><span class="count">{series.length}</span></div>
      <PosterGrid items={series} />
    {/if}
  {/if}
</div>

<style>
  .hero {
    text-align: center;
    padding: 9vh 0 20px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    transition: padding 0.2s;
  }
  .hero.compact {
    padding: 4px 0 6px;
  }
  .hero h1 {
    font-size: clamp(26px, 4vw, 40px);
    letter-spacing: -0.02em;
  }
  .hero p {
    margin: 0 0 14px;
  }
  .searchbox {
    width: 100%;
    max-width: 720px;
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 0 18px;
    height: 56px;
    border-radius: 16px;
    background: var(--surface);
    border: 1px solid var(--border);
    color: var(--text-3);
    box-shadow: 0 10px 40px rgba(0, 0, 0, 0.25);
    transition: border-color 0.15s, box-shadow 0.15s;
  }
  .searchbox:focus-within {
    border-color: var(--accent);
    box-shadow: 0 0 0 4px rgba(255, 106, 77, 0.15), 0 10px 40px rgba(0, 0, 0, 0.25);
  }
  .searchbox input {
    flex: 1;
    min-width: 0;
    border: 0;
    outline: 0;
    background: transparent;
    font-size: 18px;
    color: var(--text);
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 12px;
    flex-wrap: wrap;
    margin-top: 18px;
  }
  .seg {
    display: inline-flex;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 3px;
  }
  .seg button {
    border: 0;
    background: transparent;
    padding: 6px 14px;
    border-radius: 8px;
    cursor: pointer;
    font-weight: 600;
    font-size: 13.5px;
    color: var(--text-2);
  }
  .seg button span {
    color: var(--text-3);
    margin-left: 4px;
    font-size: 12px;
  }
  .seg button.on {
    background: var(--surface-3);
    color: var(--text);
  }
  .catsel {
    width: auto;
    max-width: 320px;
    padding: 7px 10px;
  }
  .took {
    margin-left: auto;
    font-size: 12px;
  }
</style>
