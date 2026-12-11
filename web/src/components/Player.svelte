<script>
  import { player, closePlayer, playProvider } from '../lib/player.svelte.js';
  import { toast } from '../lib/state.svelte.js';
  import Icon from './Icon.svelte';

  let video = $state();
  let failed = $state(false);

  $effect(() => {
    // A new source starts with no error.
    player.src;
    failed = false;
  });

  const absolute = $derived(player.src ? new URL(player.src, location.href).href : '');

  function close() {
    if (video) {
      video.pause();
      video.removeAttribute('src');
      video.load();
    }
    closePlayer();
  }

  async function copy() {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(absolute);
      } else {
        // The Clipboard API needs HTTPS. This works on plain HTTP.
        const ta = document.createElement('textarea');
        ta.value = absolute;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        ta.remove();
      }
      toast('Stream URL copied', 'ok');
    } catch {
      toast('Could not copy. Select the URL and copy it.', 'error');
    }
  }

  // A playlist file opens in VLC (or the default player) on most computers.
  const playlist = $derived(
    absolute ? 'data:audio/x-mpegurl;charset=utf-8,' + encodeURIComponent(`#EXTM3U\n#EXTINF:-1,${player.title}\n${absolute}\n`) : ''
  );
  const playlistName = $derived((player.title || 'stream').replace(/[\\/:*?"<>|]+/g, ' ').trim() + '.m3u');

  function key(e) {
    if (e.key === 'Escape') close();
  }
</script>

<svelte:window onkeydown={key} />

{#if player.open}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="backdrop" onclick={close}>
    <div class="win card" onclick={(e) => e.stopPropagation()} role="dialog" tabindex="-1" aria-modal="true" aria-label="Video player">
      <header>
        <div class="t">
          <Icon name="play" size={14} />
          <span>{player.title}</span>
          <span class="chip">{player.local ? 'From library' : 'Stream via server'}</span>
          {#if player.ext}<span class="chip">{player.ext.toUpperCase()}</span>{/if}
        </div>
        <button class="btn ghost icon" onclick={close} aria-label="Close"><Icon name="x" size={18} /></button>
      </header>

      {#if player.busy}
        <div class="msg">
          <h3>No free provider connection</h3>
          <p class="muted">All connections of this provider are in use by:</p>
          <ul>{#each player.busy as b}<li>{b.title}</li>{/each}</ul>
          <p class="muted">The app can pause a download while you watch. The download goes back to the queue and continues from the same point about one minute after the stream stops.</p>
          <div class="row">
            <button class="btn" onclick={close}>Cancel</button>
            <button class="btn primary" onclick={() => playProvider(player.pending, true)}><Icon name="pause" size={15} /> Pause download and play</button>
          </div>
        </div>
      {:else if player.error}
        <div class="msg"><h3>Cannot start the stream</h3><p class="muted">{player.error}</p></div>
      {:else if !player.src}
        <div class="msg center"><span class="spinner"></span></div>
      {:else}
        <div class="stage">
          <!-- svelte-ignore a11y_media_has_caption -->
          <video bind:this={video} src={player.src} controls autoplay playsinline preload="auto" onerror={() => (failed = true)}></video>
          {#if failed}
            <div class="overlay">
              <Icon name="alert" size={28} />
              <h3>This browser cannot play this file</h3>
              <p>The video or audio format{#if player.ext} ({player.ext.toUpperCase()}){/if} is not supported here. Open the stream in VLC, which plays all formats. The stream still goes through the server.</p>
            </div>
          {/if}
        </div>
        <div class="ext">
          <span class="faint lbl">Play in another app</span>
          <input class="input mono url" readonly value={absolute} onfocus={(e) => e.currentTarget.select()} />
          <button class="btn sm" onclick={copy}>Copy URL</button>
          <a class="btn sm" href={playlist} download={playlistName}>Download .m3u</a>
          <a class="btn sm" href={'vlc://' + absolute}>Open in VLC</a>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 150;
    background: rgba(3, 4, 8, 0.85);
    backdrop-filter: blur(6px);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
  }
  .win {
    width: 100%;
    max-width: 1200px;
    overflow: hidden;
    box-shadow: var(--shadow);
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 10px 12px 10px 16px;
    border-bottom: 1px solid var(--border);
  }
  .t {
    display: flex;
    align-items: center;
    gap: 9px;
    min-width: 0;
    font-weight: 650;
  }
  .t span:not(.chip) {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .stage {
    position: relative;
    background: #000;
  }
  video {
    display: block;
    width: 100%;
    max-height: 72vh;
    background: #000;
  }
  .overlay {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 24px;
    text-align: center;
    background: rgba(0, 0, 0, 0.82);
    color: var(--warn);
  }
  .overlay p {
    color: var(--text-2);
    max-width: 520px;
    margin: 0;
  }
  .ext {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 12px 16px;
    flex-wrap: wrap;
  }
  .lbl {
    font-size: 12px;
    font-weight: 600;
  }
  .url {
    flex: 1;
    min-width: 220px;
    padding: 6px 10px;
    font-size: 12px;
  }
  .msg {
    padding: 22px 20px;
  }
  .msg h3 {
    margin-bottom: 8px;
  }
  .msg ul {
    margin: 6px 0 12px;
  }
  .row {
    display: flex;
    gap: 10px;
    justify-content: flex-end;
    margin-top: 14px;
  }
  .center {
    display: flex;
    justify-content: center;
    padding: 60px;
  }
</style>
