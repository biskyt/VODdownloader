<script>
  import { img } from '../lib/api.js';
  import Icon from './Icon.svelte';
  let { item, info, kind, children } = $props();
  let posterFailed = $state(false);
  const poster = $derived(info?.poster || info?.cover || item?.poster);
  const backdrop = $derived(info?.backdrop || poster);
  const rating = $derived(Number(info?.rating || item?.rating || 0));
</script>

<div class="hero">
  {#if backdrop}<div class="bg" style="background-image:url('{img(backdrop)}')"></div>{/if}
  <div class="shade"></div>
  <div class="inner">
    <button class="btn ghost back" onclick={() => history.back()}><Icon name="back" size={16} /> Back</button>
    <div class="row">
      <div class="poster">
        {#if poster && !posterFailed}
          <img src={img(poster)} alt="" onerror={() => (posterFailed = true)} />
        {:else}
          <div class="ph"><Icon name={kind === 'movie' ? 'film' : 'tv'} size={42} /></div>
        {/if}
      </div>
      <div class="text">
        <div class="kicker">
          <span class="chip accent">{kind === 'movie' ? 'Movie' : 'Series'}</span>
          {#if item?.category}<span class="chip">{item.category}</span>{/if}
          {#if item?.in_library === 'yes'}<span class="chip ok"><Icon name="check" size={12} stroke={3} /> In library</span>{/if}
          {#if item?.in_library === 'partial'}<span class="chip warn">Partly in library</span>{/if}
        </div>
        <h1>{item?.title}{#if item?.year}<span class="yr">&nbsp;({item.year})</span>{/if}</h1>
        <div class="facts">
          {#if rating > 0}<span class="rt"><Icon name="star" size={13} stroke={0} /> {rating.toFixed(1)}</span>{/if}
          {#if info?.genre}<span>{info.genre}</span>{/if}
          {#if info?.duration}<span>{info.duration}</span>{/if}
          {#if info?.released}<span>{info.released}</span>{/if}
        </div>
        {#if info?.plot}<p class="plot">{info.plot}</p>{/if}
        {#if info?.cast}<p class="small"><span class="faint">Cast</span> {info.cast}</p>{/if}
        {#if info?.director}<p class="small"><span class="faint">Director</span> {info.director}</p>{/if}
        {#if item && item.name !== item.title}<p class="small faint">Provider name: {item.name}</p>{/if}
        <div class="actions">{@render children?.()}</div>
      </div>
    </div>
  </div>
</div>

<style>
  .hero {
    position: relative;
    overflow: hidden;
    border-bottom: 1px solid var(--border);
  }
  .bg {
    position: absolute;
    inset: -40px;
    background-size: cover;
    background-position: center;
    filter: blur(28px) saturate(130%);
    opacity: 0.45;
    transform: scale(1.1);
  }
  .shade {
    position: absolute;
    inset: 0;
    background: linear-gradient(180deg, rgba(11, 14, 20, 0.3), var(--bg) 96%);
  }
  .inner {
    position: relative;
    max-width: 1600px;
    margin: 0 auto;
    padding: 18px 28px 34px;
  }
  .back {
    margin-bottom: 14px;
  }
  .row {
    display: flex;
    gap: 34px;
    align-items: flex-start;
  }
  .poster {
    flex: none;
    width: 250px;
    aspect-ratio: 2/3;
    border-radius: 14px;
    overflow: hidden;
    box-shadow: 0 20px 50px rgba(0, 0, 0, 0.5);
    background: var(--surface-2);
    border: 1px solid var(--border);
  }
  .poster img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .ph {
    height: 100%;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--text-3);
  }
  .text {
    min-width: 0;
    flex: 1;
    max-width: 900px;
  }
  .kicker {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
    margin-bottom: 12px;
  }
  h1 {
    font-size: clamp(26px, 3.4vw, 42px);
    letter-spacing: -0.02em;
  }
  .yr {
    color: var(--text-2);
    font-weight: 500;
  }
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 16px;
    margin: 10px 0 14px;
    color: var(--text-2);
    font-size: 14px;
  }
  .rt {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: #ffd166;
    font-weight: 700;
  }
  .plot {
    font-size: 15.5px;
    line-height: 1.6;
    color: #cfd6e4;
    margin: 0 0 12px;
  }
  .small {
    font-size: 13.5px;
    margin: 4px 0;
    color: var(--text-2);
  }
  .actions {
    margin-top: 20px;
    display: flex;
    gap: 10px;
    flex-wrap: wrap;
    align-items: center;
  }
  @media (max-width: 700px) {
    .inner {
      padding: 12px 14px 24px;
    }
    .row {
      flex-direction: column;
      gap: 18px;
    }
    .poster {
      width: 150px;
    }
  }
</style>
