<script>
  import { onMount } from 'svelte';
  import { api, ago } from '../lib/api.js';
  import Icon from './Icon.svelte';

  // Shows the external IP address and country, so you can see that the
  // traffic goes through your VPN.
  let info = $state(null);
  let busy = $state(false);

  async function load(refresh = false) {
    busy = true;
    try {
      info = await api.get('/api/ip' + (refresh ? '?refresh=1' : ''));
    } catch (e) {
      info = { error: e.message };
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    load();
    const t = setInterval(() => load(), 5 * 60 * 1000);
    return () => clearInterval(t);
  });

  const title = $derived.by(() => {
    if (!info) return 'Looking up the external IP address…';
    const lines = [];
    if (info.ip) lines.push(`External IP: ${info.ip}${info.country ? ` (${info.country})` : ''}`);
    if (info.org) lines.push(info.org);
    if (info.vpn === true) lines.push(`VPN: yes, ${info.vpn_reason}`);
    else if (info.vpn === false) lines.push('VPN: not detected');
    else if (info.ip) lines.push('VPN: unknown (this service does not report it)');
    if (info.stale) lines.push('The last lookup failed. This is the last known address.');
    if (info.error) lines.push(`Error: ${info.error}`);
    if (info.source) lines.push(`Source: ${info.source}, ${ago(info.checked_at)}`);
    lines.push('Click to check again.');
    return lines.join('\n');
  });
</script>

<button class="ip" class:vpn={info?.vpn === true} class:warn={info?.vpn === false} class:err={info && !info.ip} class:stale={info?.stale} onclick={() => load(true)} disabled={busy} {title}>
  {#if info?.vpn === true}
    <span class="ic shield"><Icon name="shield" size={15} stroke={2.2} /></span>
  {:else}
    <span class="ic"><Icon name="globe" size={14} /></span>
  {/if}
  {#if !info}
    <span class="txt faint">Checking IP…</span>
  {:else if info.ip}
    <span class="txt mono">{info.ip}{#if info.country}<span class="cc">&nbsp;-&nbsp;{info.country}</span>{/if}</span>
  {:else}
    <span class="txt">IP unknown</span>
  {/if}
</button>

<style>
  .ip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 5px 10px;
    border-radius: 8px;
    border: 1px solid var(--border);
    background: var(--bg-2);
    color: var(--text-2);
    font-size: 12.5px;
    cursor: pointer;
    white-space: nowrap;
    transition: border-color 0.15s, opacity 0.15s;
  }
  .ip:hover {
    border-color: #36415a;
  }
  .ip:disabled {
    opacity: 0.6;
    cursor: progress;
  }
  .ic {
    display: inline-flex;
    color: var(--text-3);
  }
  .shield {
    color: var(--ok);
  }
  .ip.vpn {
    border-color: rgba(62, 207, 142, 0.35);
  }
  .ip.err,
  .ip.stale {
    border-color: rgba(255, 93, 108, 0.4);
    color: var(--err);
  }
  .txt.mono {
    font-size: 12px;
    color: var(--text);
  }
  .cc {
    font-weight: 700;
  }
</style>
