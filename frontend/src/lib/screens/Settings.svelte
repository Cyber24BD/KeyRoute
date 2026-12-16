<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Status } from "../../../bindings/keyroute/models";
  import { errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let status = $state<Status | null>(null);
  let port = $state<number>(11435);
  let saving = $state(false);

  async function load() {
    try {
      status = await AppService.GetStatus();
      port = status.port;
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  onMount(load);

  async function savePort() {
    if (port < 1024 || port > 65535) {
      toasts.error("Port must be between 1024 and 65535");
      return;
    }
    saving = true;
    try {
      await AppService.SetSetting("port", String(port));
      toasts.success(`Port saved as ${port}. Restart KeyRoute for the new port to take effect.`);
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      saving = false;
    }
  }
</script>

<div class="space-y-6">
  <div>
    <h1 class="text-2xl font-bold tracking-tight">Settings</h1>
    <p class="text-sm text-slate-500 dark:text-slate-400">Local server, storage locations and routing behavior.</p>
  </div>

  {#if status}
    <div class="card p-5">
      <h2 class="text-sm font-semibold">Local endpoint</h2>
      <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
        KeyRoute listens only on 127.0.0.1. The active port is shown below; changing it requires a restart.
      </p>
      <div class="mt-4 flex flex-wrap items-end gap-3">
        <div>
          <label class="label" for="port">Preferred port</label>
          <input id="port" class="input w-40" type="number" min="1024" max="65535" bind:value={port} />
        </div>
        <button class="btn-primary" onclick={savePort} disabled={saving || port === status.port}>{saving ? "Saving…" : "Save port"}</button>
        <div class="text-xs text-slate-500">
          Currently serving: <code class="rounded bg-slate-100 px-1.5 py-0.5 dark:bg-slate-800">{status.openaiBaseUrl}</code>
        </div>
      </div>
    </div>

    <div class="card p-5">
      <h2 class="text-sm font-semibold">Storage</h2>
      <dl class="mt-3 space-y-3 text-sm">
        <div>
          <dt class="text-slate-500 dark:text-slate-400">Data directory</dt>
          <dd class="break-all font-mono text-xs">{status.dataDir}</dd>
        </div>
        <div>
          <dt class="text-slate-500 dark:text-slate-400">Database file (SQLite)</dt>
          <dd class="break-all font-mono text-xs">{status.database}</dd>
        </div>
        <div>
          <dt class="text-slate-500 dark:text-slate-400">API keys</dt>
          <dd class="{status.usingFallbackSecrets ? 'text-amber-600 dark:text-amber-400' : ''}">
            {status.usingFallbackSecrets
              ? "OS keychain unavailable — using a local fallback file in the data directory."
              : "Stored in the OS keychain when available; falls back to a local file otherwise."}
          </dd>
        </div>
      </dl>
    </div>

    <div class="card p-5">
      <h2 class="text-sm font-semibold">Auto model</h2>
      <p class="mt-2 text-sm text-slate-600 dark:text-slate-300">
        Clients send <code class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs dark:bg-slate-800">"model": "auto"</code>.
        KeyRoute tries enabled models in the priority order set on the Models screen, skipping models whose capabilities do not
        fit the request (for example vision models for image input). On any failure before the first token it automatically
        tries the next candidate; the first successful response is returned as a normal local response.
      </p>
      <p class="mt-2 text-sm text-slate-500 dark:text-slate-400">Currently {status.autoCandidates} enabled candidate models.</p>
    </div>
  {/if}
</div>
