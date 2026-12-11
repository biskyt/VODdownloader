<script>
  import { img } from '../lib/api.js';
  import Icon from './Icon.svelte';
  let { item, showCategory = true } = $props();
  let failed = $state(false);
  const href = $derived(`#/${item.kind === 'movie' ? 'movie' : 'series'}/${item.provider_id}/${encodeURIComponent(item.id)}`);
  const initials = $derived(
    (item.title || item.name || '?')
      .split(/\s+/)
      .slice(0, 2)
      .map((w) => w[0])
      .join('')
      .toUpperCase()
  );
</script>

<a class="poster-card" {href} title={item.name}>
  <div class="art">
    {#if item.poster && !failed}
      <img src={img(item.poster)} alt="" loading="lazy" decoding="async" onerror={() => (failed = true)} />
    {:else}
      <div class="placeholder">
        <Icon name={item.kind === 'movie' ? 'film' : 'tv'} size={28} />
        <span>{initials}</span>
      </div>
    {/if}
    {#if item.in_library === 'yes'}
      <span class="badge ok" title="In your library"><Icon name="check" size={13} stroke={3} /> In library</span>
    {:else if item.in_library === 'partial'}
      <span class="badge part" title="Some episodes are in your library"><Icon name="library" size={13} stroke={2.5} /> Partial</span>
    {/if}
    {#if item.rating && item.rating !== '0' && Number(item.rating) > 0}
      <span class="rating"><Icon name="star" size={11} stroke={0} /> {Number(item.rating).toFixed(1)}</span>
    {/if}
  </div>
  <div class="meta">
    <div class="title">{item.title}</div>
    <div class="sub">
      {#if item.year}<span class="year">{item.year}</span>{/if}
      {#if showCategory && item.category}<span class="chip cat">{item.category}</span>{/if}
    </div>
  </div>
</a>

<style>
  .poster-card {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
    border-radius: var(--radius);
    outline: none;
  }
  .art {
    position: relative;
    aspect-ratio: 2 / 3;
    border-radius: var(--radius);
    overflow: hidden;
    background: linear-gradient(160deg, var(--surface-2), var(--surface));
    border: 1px solid var(--border);
    transition: transform 0.18s ease, box-shadow 0.18s ease, border-color 0.18s;
  }
  .poster-card:hover .art,
  .poster-card:focus-visible .art {
    transform: translateY(-4px);
    box-shadow: var(--shadow);
    border-color: rgba(255, 106, 77, 0.55);
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .placeholder {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    color: var(--text-3);
    font-weight: 700;
    font-size: 22px;
    letter-spacing: 0.05em;
  }
  .badge {
    position: absolute;
    top: 8px;
    left: 8px;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    font-weight: 700;
    padding: 3px 7px;
    border-radius: 6px;
    backdrop-filter: blur(6px);
  }
  .badge.ok {
    background: rgba(20, 120, 80, 0.85);
    color: #d9ffee;
  }
  .badge.part {
    background: rgba(140, 100, 20, 0.85);
    color: #fff1d1;
  }
  .rating {
    position: absolute;
    bottom: 8px;
    right: 8px;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    font-size: 11px;
    font-weight: 700;
    padding: 2px 6px;
    border-radius: 6px;
    background: rgba(0, 0, 0, 0.65);
    color: #ffd166;
  }
  .meta {
    min-width: 0;
    padding: 0 2px;
  }
  .title {
    font-weight: 600;
    font-size: 13.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sub {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 3px;
    min-width: 0;
  }
  .year {
    font-size: 12px;
    color: var(--text-3);
    font-weight: 600;
    flex: none;
  }
  .cat {
    font-size: 10.5px;
    padding: 1px 7px;
  }
</style>
