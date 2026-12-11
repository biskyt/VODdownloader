<script>
  import { api, qs } from '../lib/api.js';
  import { route, replace } from '../lib/router.svelte.js';
  import { app } from '../lib/state.svelte.js';
  import Icon from '../components/Icon.svelte';
  import PosterGrid from '../components/PosterGrid.svelte';

  let kind = $state(route.query.get('kind') === 'series' ? 'series' : 'movie');
  let cat = $state(route.query.get('cat') || '');
  let sort = $state(route.query.get('sort') || 'name');
  let cats = $state([]);
  let catFilter = $state('');
  let items = $state([]);
  let total = $state(0);
  let loadingCats = $state(false);
  let loadingItems = $state(false);
  let error = $state('');
  let reqSeq = 0;

  const pid = $derived(app.active?.id);

  async function loadCats() {
    if (!pid) return;
    loadingCats = true;
    error = '';
    try {
      cats = await api.get('/api/categories' + qs({ kind, provider: pid }));
      if (!cats.find((c) => c.id === cat)) cat = cats[0]?.id || '';
    } catch (e) {
      error = e.message;
      cats = [];
    } finally {
      loadingCats = false;
    }
  }

  async function loadItems(reset) {
    if (!pid || !cat) {
      items = [];
      total = 0;
      return;
    }
    if (!reset && (loadingItems || items.length >= total)) return;
    const my = ++reqSeq;
    loadingItems = true;
    try {
      const offset = reset ? 0 : items.length;
      const r = await api.get('/api/category-items' + qs({ kind, cat, sort, offset, limit: 240, provider: pid }));
      if (my !== reqSeq) return;
      items = reset ? r.items : [...items, ...r.items];
      total = r.total;
    } catch (e) {
      if (my === reqSeq) error = e.message;
    } finally {
      if (my === reqSeq) loadingItems = false;
    }
  }

  // Load categories when the kind or the provider changes.
  $effect(() => {
    kind;
    pid;
    loadCats();
  });
  // Load items when the category or the sort changes.
  $effect(() => {
    kind;
    cat;
    sort;
    pid;
    replace('/browse', { kind, cat, sort: sort === 'name' ? '' : sort });
    loadItems(true);
    window.scrollTo({ top: 0 });
  });

  const visibleCats = $derived(
    catFilter ? cats.filter((c) => c.name.toLowerCase().includes(catFilter.toLowerCase())) : cats
  );
  const current = $derived(cats.find((c) => c.id === cat));
</script>

<div class="page layout">
  <aside class="side card">
    <div class="tabs">
      <button class:on={kind === 'movie'} onclick={() => ((kind = 'movie'), (cat = ''))}><Icon name="film" size={16} /> Movies</button>
      <button class:on={kind === 'series'} onclick={() => ((kind = 'series'), (cat = ''))}><Icon name="tv" size={16} /> Series</button>
    </div>
    <input class="input filter" placeholder="Filter categories…" bind:value={catFilter} />
    <div class="cats">
      {#if loadingCats}
        <div class="center"><span class="spinner"></span></div>
      {:else if !cats.length}
        <div class="faint pad">No categories. Refresh the catalogue in Settings.</div>
      {/if}
      {#each visibleCats as c (c.id)}
        <button class="cat" class:on={c.id === cat} onclick={() => (cat = c.id)}>
          <span class="nm">{c.name}</span>
          <span class="n">{c.count}</span>
        </button>
      {/each}
    </div>
  </aside>

  <section class="content">
    <div class="head">
      <div>
        <h1>{current?.name || 'Browse'}</h1>
        {#if current}<div class="faint">{total} {kind === 'movie' ? 'movies' : 'series'}</div>{/if}
      </div>
      <select class="input sort" bind:value={sort}>
        <option value="name">Sort: Name</option>
        <option value="added">Sort: Recently added</option>
      </select>
    </div>
    {#if error}<div class="empty"><h3>Error</h3>{error}</div>{/if}
    <PosterGrid {items} showCategory={false} onEnd={() => loadItems(false)} />
    {#if loadingItems}<div class="center pad"><span class="spinner"></span></div>{/if}
  </section>
</div>

<style>
  .layout {
    display: grid;
    grid-template-columns: 290px 1fr;
    gap: 28px;
    align-items: start;
  }
  .side {
    position: sticky;
    top: 78px;
    max-height: calc(100vh - 100px);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .tabs {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 4px;
    padding: 8px;
    border-bottom: 1px solid var(--border);
  }
  .tabs button {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 7px;
    padding: 9px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    cursor: pointer;
    font-weight: 650;
    color: var(--text-2);
  }
  .tabs button.on {
    background: var(--surface-3);
    color: var(--text);
  }
  .filter {
    margin: 10px;
    width: auto;
    padding: 8px 10px;
  }
  .cats {
    overflow-y: auto;
    padding: 0 6px 8px;
  }
  .cat {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    text-align: left;
    padding: 8px 10px;
    border: 0;
    border-radius: 8px;
    background: transparent;
    cursor: pointer;
    font-size: 13.5px;
    color: var(--text-2);
  }
  .cat:hover {
    background: var(--surface-2);
    color: var(--text);
  }
  .cat.on {
    background: rgba(255, 106, 77, 0.14);
    color: #ffb3a1;
    font-weight: 650;
  }
  .cat .nm {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cat .n {
    font-size: 11.5px;
    color: var(--text-3);
    font-variant-numeric: tabular-nums;
  }
  .head {
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: 16px;
    margin-bottom: 20px;
  }
  .head h1 {
    font-size: 26px;
  }
  .sort {
    width: auto;
  }
  .center {
    display: flex;
    justify-content: center;
    padding: 20px;
  }
  .pad {
    padding: 16px;
  }
  @media (max-width: 860px) {
    .layout {
      grid-template-columns: 1fr;
    }
    .side {
      position: static;
      max-height: 330px;
    }
  }
</style>
