<script>
  import { app } from '../lib/state.svelte.js';
</script>

<div class="toasts" aria-live="polite">
  {#each app.toasts as t (t.id)}
    <div class="toast {t.kind}">{t.text}</div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    bottom: 20px;
    right: 20px;
    z-index: 200;
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-width: min(420px, calc(100vw - 40px));
  }
  .toast {
    padding: 12px 16px;
    border-radius: 10px;
    background: var(--surface-2);
    border: 1px solid var(--border);
    border-left: 4px solid var(--info);
    box-shadow: var(--shadow);
    font-size: 14px;
    animation: slide 0.2s ease-out;
  }
  .toast.ok {
    border-left-color: var(--ok);
  }
  .toast.error {
    border-left-color: var(--err);
  }
  @keyframes slide {
    from {
      transform: translateX(20px);
      opacity: 0;
    }
  }
</style>
