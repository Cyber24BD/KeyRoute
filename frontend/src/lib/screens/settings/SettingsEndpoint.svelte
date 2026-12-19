<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../../bindings/keyroute/appservice";
  import type { Status } from "../../../../bindings/keyroute/models";
  import type { SyncStatus } from "../../../../bindings/keyroute/internal/sync/models";
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import { errorMessage } from "../../format";
  import { toasts } from "../../toast.svelte";
  import { Save, Zap } from "lucide-svelte";

  let { onBack }: { onBack: () => void } = $props();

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

<SettingsPageHeader
  title="Local server"
  subtitle="KeyRoute listens only on 127.0.0.1. Changing the port requires a restart."
  {onBack}
/>

{#if status}
  <section class="card p-6">
    <div class="flex flex-wrap items-end gap-3">
      <div>
        <label class="label" for="port">Preferred port</label>
        <input id="port" class="input num !w-36" type="number" min="1024" max="65535" bind:value={port} />
      </div>
      <button class="btn-primary" onclick={savePort} disabled={saving || port === status.port}>
        <Save size={15} /> {saving ? "Saving…" : "Save port"}
      </button>
      {#if port !== status.port}
        <span class="pb-2.5 text-xs text-warn">Restart required for the new port</span>
      {/if}
    </div>
    <div class="mt-4 flex items-center gap-2 rounded-xl border border-line bg-surface2/50 px-3.5 py-2.5 text-xs">
      <Zap size={13} class="text-ok" />
      <span class="text-muted">Currently serving</span>
      <code class="font-mono text-ink2">{status.openaiBaseUrl}</code>
    </div>
  </section>
{:else}
  <section class="card p-6">
    <div class="h-28 animate-pulse rounded-xl bg-surface2"></div>
  </section>
{/if}
