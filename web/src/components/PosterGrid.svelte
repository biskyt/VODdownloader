<script>
  import PosterCard from './PosterCard.svelte';
  // Renders items in steps, so that thousands of results stay fast.
  let { items, step = 60, showCategory = true, onEnd = null } = $props();
  let shown = $state(60);
  let sentinel = $state();

  $effect(() => {
    // Start again when the list changes.
    items;
    shown = step;
  });

  $effect(() => {
    if (!sentinel) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          if (shown < items.length) shown = Math.min(items.length, shown + step * 2);
          else if (onEnd) onEnd();
        }
      },
      { rootMargin: '800px' }
    );
    io.observe(sentinel);
    return () => io.disconnect();
  });
</script>

<div class="grid">
  {#each items.slice(0, shown) as item (item.kind + item.provider_id + '/' + item.id)}
    <PosterCard {item} {showCategory} />
  {/each}
</div>
<div bind:this={sentinel} class="sentinel"></div>

<style>
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
    gap: 22px 16px;
  }
  @media (max-width: 600px) {
    .grid {
      grid-template-columns: repeat(auto-fill, minmax(108px, 1fr));
      gap: 16px 10px;
    }
  }
  .sentinel {
    height: 1px;
  }
</style>
