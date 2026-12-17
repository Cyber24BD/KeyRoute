<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Status } from "../../../bindings/keyroute/models";
  import PageHeader from "../components/PageHeader.svelte";
  import BackupRestore from "../components/BackupRestore.svelte";
  import CleanupPanel from "../components/CleanupPanel.svelte";
  import SyncPanel from "../components/SyncPanel.svelte";
  import {
    Server, Save, Database, ShieldCheck, ShieldAlert, FolderOpen, Route, Zap, Info, Clock,
  } from "lucide-svelte";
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

<PageHeader eyebrow="System" title="Settings" subtitle="Local server, storage locations and auto-routing behaviour." />

{#if status}
  <div class="space-y-5">
    <section class="card p-6">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-infosoft text-info"><Server size={17} /></div>
        <div>
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Local endpoint</h2>
          <p class="mt-0.5 text-xs text-muted">KeyRoute listens only on 127.0.0.1. Changing the port requires a restart.</p>
        </div>
      </div>
      <div class="mt-5 flex flex-wrap items-end gap-3">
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

    <div class="grid gap-5 lg:grid-cols-2">
      <section class="card p-6">
        <div class="flex items-start gap-3">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-oksoft text-ok"><Database size={17} /></div>
          <div>
            <h2 class="text-sm font-semibold tracking-[-0.01em]">Storage</h2>
            <p class="mt-0.5 text-xs text-muted">SQLite database and local directories. Back up this folder to preserve history.</p>
          </div>
        </div>
        <dl class="mt-5 space-y-3 text-[13px]">
          <div>
            <dt class="label !mb-1">Data directory</dt>
            <dd class="flex items-center gap-1.5 break-all font-mono text-[12px] text-ink2"><FolderOpen size={13} class="shrink-0 text-muted" />{status.dataDir}</dd>
          </div>
          <div>
            <dt class="label !mb-1">Database file</dt>
            <dd class="break-all font-mono text-[12px] text-ink2">{status.database}</dd>
          </div>
          <div>
            <dt class="label !mb-1">Schema version</dt>
            <dd class="font-mono text-[12px] text-ink2">v{status.schemaVersion}</dd>
          </div>
        </dl>
      </section>

      <section class="card p-6">
        <div class="flex items-start gap-3">
          <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl {status.usingFallbackSecrets ? 'bg-warnsoft text-warn' : 'bg-violetsoft text-violet'}">
            {#if status.usingFallbackSecrets}<ShieldAlert size={17} />{:else}<ShieldCheck size={17} />{/if}
          </div>
          <div>
            <h2 class="text-sm font-semibold tracking-[-0.01em]">API key storage</h2>
            <p class="mt-0.5 text-xs text-muted">Provider keys are kept out of the database and never written to logs.</p>
          </div>
        </div>
        <div class="mt-5 rounded-xl border px-3.5 py-3 text-[13px]
          {status.usingFallbackSecrets ? 'border-warn/25 bg-warnsoft text-warn' : 'border-ok/25 bg-oksoft text-ok'}">
          {status.usingFallbackSecrets
            ? "OS keychain unavailable — using a local fallback file in the data directory."
            : "Stored in the OS keychain when available; falls back to a local file otherwise."}
        </div>
      </section>
    </div>

    <SyncPanel />

    <BackupRestore />

    <CleanupPanel />

    <section class="card p-6">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-accentsoft text-accent"><Route size={17} /></div>
        <div class="flex-1">
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Auto model</h2>
          <p class="mt-2 text-[13px] leading-relaxed text-ink2">
            Clients send <code class="rounded-md bg-surface2 px-1.5 py-0.5 font-mono text-[12px]">"model": "auto"</code>.
            KeyRoute tries enabled models in the priority order set on the Models screen, skipping models whose capabilities
            do not fit the request (for example vision for image input). On any failure before the first token it moves to
            the next candidate, and the first successful response is returned as a normal local response.
          </p>
          <div class="mt-4 flex flex-wrap gap-2">
            <span class="chip-neutral"><Info size={11} />{status.autoCandidates} enabled candidates</span>
            <span class="chip-neutral">Fallback before first byte</span>
            <span class="chip-neutral">Capability filtered</span>
            <span class="chip-neutral">Streaming supported</span>
          </div>
        </div>
      </div>
    </section>

    <section class="card p-6">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[8px] bg-warnsoft text-warn"><Clock size={17} /></div>
        <div class="flex-1">
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Retry &amp; fallback behaviour</h2>
          <p class="mt-2 text-[13px] leading-relaxed text-ink2">
            Before falling back to the next model, KeyRoute keeps the request on the same model so a warm prompt cache is not thrown away:
          </p>
          <div class="mt-4 space-y-3 text-[13px]">
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Rate limit (429)</span>
              <span class="text-muted">wait</span>
              <span class="font-mono text-ink">5s → 20s → 30s → 60s → 120s</span>
              <span class="text-muted">on the same model, then next model</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Network offline</span>
              <span class="text-muted">background probe every 5s; request waits until internet returns, then retries the same model; no other model is tried</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Quota exhausted</span>
              <span class="text-muted">retry same model 3 times with 5s gap → if still failing, auto-disable the model (position kept) and fall back + notification. Check &amp; re-enable later from Models.</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Auth / bad request</span>
              <span class="text-muted">immediate fallback (no waiting) + notification</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Slow model</span>
              <span class="text-muted">no response within 5 minutes → skip straight to the next model with the same prompt + notification</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Transient (5xx/stream)</span>
              <span class="text-muted">one 1s same-model retry, then fallback</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-warn">Manual retry</span>
              <span class="text-muted">toggle per provider (Provider wizard) or per model (Models → Settings): retry same model only, never fall back</span>
            </div>
          </div>
        </div>
      </div>
    </section>
  </div>
{/if}
