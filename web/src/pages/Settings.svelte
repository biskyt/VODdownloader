<script>
  import { api, ago } from '../lib/api.js';
  import { route, replace } from '../lib/router.svelte.js';
  import { app, toast, refreshStatus, activate } from '../lib/state.svelte.js';
  import Icon from '../components/Icon.svelte';
  import Modal from '../components/Modal.svelte';

  let settings = $state(null);
  let form = $state(null); // provider being edited
  let testResult = $state(null);
  let testing = $state(false);
  let saving = $state(false);
  let confirmDelete = $state(null);

  async function loadSettings() {
    try {
      settings = await api.get('/api/settings');
    } catch (e) {
      toast(e.message, 'error');
    }
  }
  loadSettings();

  if (route.query.get('add')) {
    replace('/settings');
    setTimeout(() => openForm(), 0);
  }

  function openForm(p) {
    testResult = null;
    form = p
      ? { id: p.id, name: p.name, type: p.type, url: p.url, username: p.username, password: '', max_connections: p.max_connections, user_agent: p.user_agent, has_password: p.has_password }
      : { id: 0, name: '', type: 'xtream', url: '', username: '', password: '', max_connections: 1, user_agent: '' };
  }

  async function test() {
    testing = true;
    testResult = null;
    try {
      testResult = { ok: true, ...(await api.post('/api/providers/test', { ...form, max_connections: Number(form.max_connections) })) };
    } catch (e) {
      testResult = { ok: false, error: e.message };
    } finally {
      testing = false;
    }
  }

  async function save() {
    saving = true;
    try {
      const body = { ...form, max_connections: Number(form.max_connections) };
      if (form.id) await api.put(`/api/providers/${form.id}`, body);
      else await api.post('/api/providers', body);
      toast(form.id ? 'Provider saved' : 'Provider added. The catalogue is loading.', 'ok');
      form = null;
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    } finally {
      saving = false;
    }
  }

  async function refresh(p) {
    try {
      const r = await api.post(`/api/providers/${p.id}/refresh`);
      toast(r.started ? `Refreshing ${p.name}…` : 'A refresh is already running', 'info');
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  async function remove(p) {
    try {
      await api.del(`/api/providers/${p.id}`);
      toast(`${p.name} removed`, 'ok');
      confirmDelete = null;
      refreshStatus();
    } catch (e) {
      toast(e.message, 'error');
    }
  }

  async function saveSettings() {
    try {
      settings = await api.put('/api/settings', {
        tv_dir: settings.tv_dir,
        movie_dir: settings.movie_dir,
        refresh_hours: String(settings.refresh_hours),
        max_retries: String(settings.max_retries),
        retry_base_minutes: String(settings.retry_base_minutes),
        strip_prefix_regex: settings.strip_prefix_regex,
      });
      toast('Settings saved', 'ok');
    } catch (e) {
      toast(e.message, 'error');
    }
  }
</script>

<div class="page narrow">
  <h1>Settings</h1>

  <section>
    <div class="sec-head">
      <div>
        <h2>Providers</h2>
        <p class="faint">Xtream Codes accounts and M3U playlists. The active provider is used for search and browse.</p>
      </div>
      <button class="btn primary" onclick={() => openForm()}><Icon name="plus" size={16} /> Add provider</button>
    </div>

    {#if !app.providers.length}
      <div class="card empty">No providers yet.</div>
    {/if}
    <div class="providers">
      {#each app.providers as p (p.id)}
        <div class="prov card" class:active={p.active}>
          <div class="ptop">
            <div class="pname">
              <span class="dot" class:on={p.active}></span>
              <h3>{p.name}</h3>
              <span class="chip">{p.type === 'xtream' ? 'Xtream Codes' : 'M3U'}</span>
              {#if p.active}<span class="chip ok">Active</span>{/if}
            </div>
            <div class="pbtns">
              {#if !p.active}<button class="btn sm" onclick={() => activate(p.id)}>Use this provider</button>{/if}
              <button class="btn sm ghost" title="Refresh catalogue" onclick={() => refresh(p)} disabled={p.refresh.running}><Icon name="refresh" size={15} /></button>
              <button class="btn sm ghost" title="Edit" onclick={() => openForm(p)}><Icon name="edit" size={15} /></button>
              <button class="btn sm ghost danger" title="Delete" onclick={() => (confirmDelete = p)}><Icon name="trash" size={15} /></button>
            </div>
          </div>
          <div class="pinfo">
            <span class="mono faint url">{p.url}</span>
            <span><b>{p.movies.toLocaleString()}</b> <span class="faint">movies</span></span>
            <span><b>{p.series.toLocaleString()}</b> <span class="faint">series</span></span>
            <span><b>{p.max_connections}</b> <span class="faint">connection{p.max_connections === 1 ? '' : 's'}</span></span>
            {#if p.refresh.running}
              <span class="chip info"><span class="spinner tiny"></span> {p.refresh.stage}</span>
            {:else if p.refresh_error}
              <span class="chip err" title={p.refresh_error}>Refresh failed: {p.refresh_error}</span>
            {:else}
              <span class="faint">Updated {ago(p.last_refresh)}</span>
            {/if}
          </div>
        </div>
      {/each}
    </div>
  </section>

  {#if settings}
    <section>
      <div class="sec-head"><div><h2>Library</h2><p class="faint">Folders inside the container. Mount your media folders as Docker volumes.</p></div></div>
      <div class="card form">
        <label class="field">
          TV shows folder
          <input class="input mono" bind:value={settings.tv_dir} />
          <span class="hint">Files go to {'{Series}'}/Season NN/SNNENN.ext</span>
          {#if settings.dir_status.tv_dir}<span class="bad">{settings.dir_status.tv_dir}</span>{:else}<span class="good">Writable</span>{/if}
        </label>
        <label class="field">
          Movies folder
          <input class="input mono" bind:value={settings.movie_dir} />
          <span class="hint">Files go to {'{Name (Year)}/{Name (Year)}'}.ext</span>
          {#if settings.dir_status.movie_dir}<span class="bad">{settings.dir_status.movie_dir}</span>{:else}<span class="good">Writable</span>{/if}
        </label>
        <label class="field">
          Title prefix pattern
          <input class="input mono" bind:value={settings.strip_prefix_regex} />
          <span class="hint">A regular expression that removes provider prefixes such as “EN - ” or “|DE|” from titles and file names.
            <button class="link" onclick={(e) => { e.preventDefault(); settings.strip_prefix_regex = settings.default_strip_prefix_regex; }}>Use default</button></span>
        </label>
      </div>
    </section>

    <section>
      <div class="sec-head"><div><h2>Downloads and catalogue</h2></div></div>
      <div class="card form grid3">
        <label class="field">
          Automatic retries
          <input class="input" type="number" min="0" max="100" bind:value={settings.max_retries} />
          <span class="hint">Attempts after a failure before the download stops.</span>
        </label>
        <label class="field">
          First retry delay (minutes)
          <input class="input" type="number" min="1" max="60" bind:value={settings.retry_base_minutes} />
          <span class="hint">The delay doubles after each failure, to a maximum of 1 hour. Partial files resume.</span>
        </label>
        <label class="field">
          Catalogue refresh (hours)
          <input class="input" type="number" min="0" max="1000" bind:value={settings.refresh_hours} />
          <span class="hint">0 = only manual refresh.</span>
        </label>
      </div>
      <div class="save"><button class="btn primary" onclick={saveSettings}>Save settings</button></div>
    </section>
  {/if}
  <p class="faint ver">VOD Downloader {app.status?.version || ''}</p>
</div>

{#if form}
  <Modal title={form.id ? 'Edit provider' : 'Add provider'} onclose={() => (form = null)}>
    <div class="mform">
      <div class="seg">
        <button class:on={form.type === 'xtream'} onclick={() => (form.type = 'xtream')} disabled={!!form.id}>Xtream Codes</button>
        <button class:on={form.type === 'm3u'} onclick={() => (form.type = 'm3u')} disabled={!!form.id}>M3U playlist</button>
      </div>
      <label class="field">Name<input class="input" bind:value={form.name} placeholder="My provider" /></label>
      <label class="field">
        {form.type === 'xtream' ? 'Server URL' : 'Playlist URL or file path'}
        <input class="input mono" bind:value={form.url} placeholder={form.type === 'xtream' ? 'http://provider.example:8080' : 'https://example.com/playlist.m3u'} />
      </label>
      {#if form.type === 'xtream'}
        <div class="two">
          <label class="field">User name<input class="input" bind:value={form.username} autocomplete="off" /></label>
          <label class="field">
            Password
            <input class="input" type="password" bind:value={form.password} autocomplete="new-password" placeholder={form.id && form.has_password ? 'Unchanged' : ''} />
          </label>
        </div>
      {/if}
      <div class="two">
        <label class="field">
          Max connections
          <input class="input" type="number" min="1" max="20" bind:value={form.max_connections} />
          <span class="hint">Parallel downloads. Most providers allow 1.</span>
        </label>
        <label class="field">
          User agent <span class="hint">Optional</span>
          <input class="input mono" bind:value={form.user_agent} placeholder="VLC/3.0.20 LibVLC/3.0.20" />
        </label>
      </div>
      {#if testResult}
        <div class="test" class:ok={testResult.ok}>
          {#if testResult.ok && testResult.account}
            Connected. Status: {testResult.account.status}{#if testResult.account.exp_date}, expires {testResult.account.exp_date}{/if}, max connections: {testResult.account.max_connections}.
          {:else if testResult.ok}
            Playlist read: {testResult.movies} movies, {testResult.series} series ({testResult.episodes} episodes).
          {:else}
            {testResult.error}
          {/if}
        </div>
      {/if}
    </div>
    {#snippet footer()}
      <button class="btn" onclick={test} disabled={testing || !form.url}>{#if testing}<span class="spinner tiny"></span>{/if} Test connection</button>
      <button class="btn primary" onclick={save} disabled={saving || !form.name || !form.url}>Save</button>
    {/snippet}
  </Modal>
{/if}

{#if confirmDelete}
  <Modal title="Delete provider?" onclose={() => (confirmDelete = null)} width={440}>
    <p>Delete <b>{confirmDelete.name}</b>? This removes its catalogue and its queued downloads. Files on disk stay.</p>
    {#snippet footer()}
      <button class="btn" onclick={() => (confirmDelete = null)}>Cancel</button>
      <button class="btn primary" onclick={() => remove(confirmDelete)}>Delete</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .narrow {
    max-width: 1000px;
  }
  h1 {
    font-size: 28px;
  }
  section {
    margin-top: 30px;
  }
  .sec-head {
    display: flex;
    justify-content: space-between;
    align-items: flex-end;
    gap: 16px;
    margin-bottom: 14px;
  }
  .sec-head h2 {
    font-size: 19px;
  }
  .sec-head p {
    margin: 4px 0 0;
    font-size: 13.5px;
  }
  .providers {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .prov {
    padding: 14px 16px;
  }
  .prov.active {
    border-color: rgba(62, 207, 142, 0.45);
  }
  .ptop {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }
  .pname {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .pname h3 {
    font-size: 16px;
  }
  .pbtns {
    display: flex;
    gap: 4px;
  }
  .pinfo {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 18px;
    align-items: center;
    margin-top: 10px;
    font-size: 13.5px;
  }
  .url {
    flex-basis: 100%;
    word-break: break-all;
  }
  .dot {
    width: 9px;
    height: 9px;
    border-radius: 50%;
    background: var(--surface-3);
  }
  .dot.on {
    background: var(--ok);
    box-shadow: 0 0 0 3px rgba(62, 207, 142, 0.2);
  }
  .form {
    padding: 18px;
    display: flex;
    flex-direction: column;
    gap: 18px;
  }
  .grid3 {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
  }
  @media (max-width: 760px) {
    .grid3 {
      grid-template-columns: 1fr;
    }
  }
  .good {
    color: var(--ok);
    font-size: 12px;
  }
  .bad {
    color: var(--err);
    font-size: 12px;
  }
  .save {
    display: flex;
    justify-content: flex-end;
    margin-top: 14px;
  }
  .link {
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    padding: 0;
    font-size: 12px;
  }
  .mform {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .two {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
  .seg {
    display: grid;
    grid-template-columns: 1fr 1fr;
    background: var(--bg-2);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 3px;
  }
  .seg button {
    border: 0;
    background: transparent;
    padding: 8px;
    border-radius: 8px;
    cursor: pointer;
    font-weight: 650;
    color: var(--text-2);
  }
  .seg button.on {
    background: var(--surface-3);
    color: var(--text);
  }
  .seg button:disabled:not(.on) {
    opacity: 0.4;
    cursor: not-allowed;
  }
  .test {
    padding: 10px 12px;
    border-radius: 8px;
    background: rgba(255, 93, 108, 0.12);
    color: var(--err);
    font-size: 13.5px;
  }
  .test.ok {
    background: rgba(62, 207, 142, 0.12);
    color: var(--ok);
  }
  .tiny {
    width: 12px;
    height: 12px;
    border-width: 2px;
  }
  .ver {
    margin-top: 40px;
    font-size: 12px;
    text-align: center;
  }
</style>
