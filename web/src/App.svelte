<script>
  import { onMount } from 'svelte';
  import { route, go } from './lib/router.svelte.js';
  import { app, startPolling, activate, toast } from './lib/state.svelte.js';
  import { bytes } from './lib/api.js';
  import Icon from './components/Icon.svelte';
  import Toasts from './components/Toasts.svelte';
  import IpBadge from './components/IpBadge.svelte';
  import Player from './components/Player.svelte';
  import Search from './pages/Search.svelte';
  import Browse from './pages/Browse.svelte';
  import Movie from './pages/Movie.svelte';
  import Series from './pages/Series.svelte';
  import Queue from './pages/Queue.svelte';
  import Settings from './pages/Settings.svelte';

  onMount(startPolling);

  const page = $derived(route.parts[0] || 'search');
  const nav = [
    { id: 'search', label: 'Search', icon: 'search' },
    { id: 'browse', label: 'Browse', icon: 'grid' },
    { id: 'queue', label: 'Queue', icon: 'download' },
    { id: 'settings', label: 'Settings', icon: 'settings' },
  ];
  const queueCount = $derived(
    app.status ? (app.status.queue.queued || 0) + (app.status.queue.downloading || 0) : 0
  );
  const failedCount = $derived(app.status?.queue.failed || 0);

  let menuOpen = $state(false);
  async function pick(p) {
    menuOpen = false;
    if (p.active) return;
    await activate(p.id);
    toast(`Switched to ${p.name}`, 'ok');
    if (page === 'movie' || page === 'series') go('/search');
  }
</script>

<svelte:window onclick={() => (menuOpen = false)} />

<header class="top">
  <div class="inner">
    <a href="#/search" class="brand">
      <img src="/favicon.svg" alt="" width="30" height="30" />
      <span>VOD<b>Downloader</b></span>
    </a>
    <nav>
      {#each nav as n}
        <a href="#/{n.id}" class:active={page === n.id || (n.id === 'browse' && (page === 'movie' || page === 'series') && false)}>
          <Icon name={n.icon} size={17} />
          <span class="lbl">{n.label}</span>
          {#if n.id === 'queue' && queueCount > 0}<span class="pill">{queueCount}</span>{/if}
          {#if n.id === 'queue' && failedCount > 0}<span class="pill err">{failedCount}</span>{/if}
        </a>
      {/each}
    </nav>
    <div class="right">
      <IpBadge />
      {#if app.status?.streams > 0}
        <span class="speed streaming" title="A stream uses a provider connection"><Icon name="play" size={12} /> Streaming</span>
      {/if}
      {#if app.status && app.status.active > 0 && app.status.speed > 0}
        <a class="speed" href="#/queue" title="Download speed">
          <Icon name="download" size={15} />
          {bytes(app.status.speed)}/s
        </a>
      {:else if app.status?.paused}
        <a class="speed paused" href="#/queue"><Icon name="pause" size={14} /> Paused</a>
      {/if}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="switcher" onclick={(e) => e.stopPropagation()}>
        <button class="btn" onclick={() => (menuOpen = !menuOpen)} disabled={!app.providers.length}>
          <Icon name="plug" size={16} />
          <span class="pname">{app.active ? app.active.name : 'No provider'}</span>
          <Icon name="down" size={15} />
        </button>
        {#if menuOpen}
          <div class="menu card">
            <div class="menu-h">Switch provider</div>
            {#each app.providers as p}
              <button class="item" class:on={p.active} onclick={() => pick(p)}>
                <span class="dot" class:on={p.active}></span>
                <span class="nm">{p.name}</span>
                <span class="faint small">{p.type === 'xtream' ? 'Xtream' : 'M3U'}</span>
              </button>
            {/each}
            <a class="item manage" href="#/settings" onclick={() => (menuOpen = false)}><Icon name="settings" size={15} /> Manage providers</a>
          </div>
        {/if}
      </div>
    </div>
  </div>
</header>

<main>
  {#if app.status && app.providers.length === 0 && page !== 'settings'}
    <div class="page">
      <div class="welcome card">
        <img src="/favicon.svg" alt="" width="56" height="56" />
        <h1>Welcome to VOD Downloader</h1>
        <p class="muted">Add an Xtream Codes or M3U provider to start. The app then loads the movie and series catalogue.</p>
        <a class="btn primary" href="#/settings?add=1"><Icon name="plus" size={16} /> Add a provider</a>
      </div>
    </div>
  {:else if page === 'search'}
    <Search />
  {:else if page === 'browse'}
    <Browse />
  {:else if page === 'movie'}
    {#key route.path}<Movie pid={route.parts[1]} id={decodeURIComponent(route.parts[2] || '')} />{/key}
  {:else if page === 'series'}
    {#key route.path}<Series pid={route.parts[1]} id={decodeURIComponent(route.parts[2] || '')} />{/key}
  {:else if page === 'queue'}
    <Queue />
  {:else if page === 'settings'}
    <Settings />
  {:else}
    <div class="page empty"><h3>Page not found</h3></div>
  {/if}
</main>

<Player />
<Toasts />

<style>
  .top {
    position: sticky;
    top: 0;
    z-index: 50;
    background: rgba(11, 14, 20, 0.82);
    backdrop-filter: saturate(160%) blur(14px);
    border-bottom: 1px solid var(--border);
  }
  .inner {
    max-width: 1600px;
    margin: 0 auto;
    display: flex;
    align-items: center;
    gap: 22px;
    padding: 10px 28px;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    font-size: 17px;
    letter-spacing: -0.01em;
    flex: none;
  }
  .brand b {
    font-weight: 750;
    background: var(--accent-grad);
    -webkit-background-clip: text;
    background-clip: text;
    color: transparent;
    margin-left: 2px;
  }
  nav {
    display: flex;
    gap: 4px;
  }
  nav a {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 14px;
    border-radius: 9px;
    color: var(--text-2);
    font-weight: 600;
    font-size: 14px;
    transition: background 0.15s, color 0.15s;
  }
  nav a:hover {
    color: var(--text);
    background: var(--surface);
  }
  nav a.active {
    color: var(--text);
    background: var(--surface-2);
    box-shadow: inset 0 -2px 0 var(--accent);
  }
  .pill {
    background: var(--accent-grad);
    color: #fff;
    font-size: 11px;
    font-weight: 700;
    padding: 1px 7px;
    border-radius: 999px;
  }
  .pill.err {
    background: var(--err);
  }
  .right {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .speed {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 13px;
    font-weight: 650;
    color: var(--ok);
    font-variant-numeric: tabular-nums;
  }
  .speed.streaming {
    color: var(--info);
  }
  .speed.paused {
    color: var(--warn);
  }
  .switcher {
    position: relative;
  }
  .pname {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .menu {
    position: absolute;
    right: 0;
    top: calc(100% + 8px);
    min-width: 260px;
    padding: 6px;
    box-shadow: var(--shadow);
    z-index: 60;
  }
  .menu-h {
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: var(--text-3);
    padding: 8px 10px 6px;
    font-weight: 700;
  }
  .item {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 9px 10px;
    border: 0;
    background: transparent;
    border-radius: 8px;
    cursor: pointer;
    text-align: left;
    font-size: 14px;
  }
  .item:hover {
    background: var(--surface-2);
  }
  .item .nm {
    flex: 1;
  }
  .item.on .nm {
    font-weight: 650;
  }
  .small {
    font-size: 12px;
  }
  .manage {
    border-top: 1px solid var(--border);
    margin-top: 4px;
    border-radius: 0 0 8px 8px;
    color: var(--text-2);
  }
  .dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--surface-3);
  }
  .dot.on {
    background: var(--ok);
    box-shadow: 0 0 0 3px rgba(62, 207, 142, 0.2);
  }
  .welcome {
    max-width: 560px;
    margin: 10vh auto;
    padding: 40px;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 14px;
  }
  .welcome h1 {
    font-size: 26px;
  }
  @media (max-width: 860px) {
    .inner {
      padding: 10px 14px;
      gap: 10px;
      flex-wrap: wrap;
    }
    .brand span,
    .lbl {
      display: none;
    }
    nav a {
      padding: 8px 11px;
    }
    .pname {
      max-width: 100px;
    }
  }
</style>
