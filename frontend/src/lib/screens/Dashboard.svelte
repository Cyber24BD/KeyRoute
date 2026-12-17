<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Status } from "../../../bindings/keyroute/models";
  import type { SyncStatus } from "../../../bindings/keyroute/internal/sync/models";
  import PageHeader from "../components/PageHeader.svelte";
  import {
    Copy, Check, RefreshCw, KeyRound, Route, ChartColumn, ScrollText,
    Activity, Coins, Zap, MessageSquare, Wrench, ArrowUpRight, Database, ShieldCheck, CircleDot,
    Cloud, CloudOff, Users, TriangleAlert,
  } from "lucide-svelte";
  import { formatCompact, formatCost, formatDate, formatNumber, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let { onNavigate }: { onNavigate: (tab: string) => void } = $props();
  let status = $state<Status | null>(null);
  let syncStatus = $state<SyncStatus | null>(null);
  let loading = $state(true);
  let syncing = $state(false);
  let copied = $state(false);

  async function refresh() {
    loading = true;
    try {
      const [s, sync] = await Promise.all([
        AppService.GetStatus(),
        AppService.GetSyncStatus().catch(() => null),
      ]);
      status = s;
      syncStatus = sync;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  async function syncNow() {
    syncing = true;
    try {
      const result = await AppService.SyncNow();
      toasts.success(`Synced — pulled ${result.pulled}, applied ${result.applied}, pushed ${result.pushed}.`);
      await refresh();
    } catch (e) {
      toasts.error(errorMessage(e));
      await refresh();
    } finally {
      syncing = false;
    }
  }

  async function copyEndpoint() {
    if (!status) return;
    try {
      await navigator.clipboard.writeText(status.openaiBaseUrl);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch {
      toasts.error("Clipboard is unavailable in this webview.");
    }
  }

  onMount(() => {
    refresh();
    const timer = setInterval(async () => {
      if (syncing) return;
      try {
        const [s, sync] = await Promise.all([
          AppService.GetStatus(),
          AppService.GetSyncStatus().catch(() => syncStatus),
        ]);
        status = s;
        syncStatus = sync;
      } catch {
        // keep the last dashboard state on polling failures
      }
    }, 12000);
    return () => clearInterval(timer);
  });
</script>

<PageHeader eyebrow="Overview" title="Dashboard" subtitle="Your local OpenAI-compatible endpoint and lifetime usage at a glance.">
  {#snippet actions()}
    <button class="btn-secondary" onclick={refresh} disabled={loading}>
      <RefreshCw size={15} class={loading ? "animate-spin" : ""} /> Refresh
    </button>
  {/snippet}
</PageHeader>

{#if status}
  <div class="space-y-5">
    <!-- Endpoint hero -->
    <section class="card relative overflow-hidden p-6">
      <div class="pointer-events-none absolute -right-24 -top-24 h-64 w-64 rounded-full bg-accentsoft/70 blur-2xl"></div>
      <div class="relative flex flex-wrap items-center justify-between gap-5">
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <span class="eyebrow">OpenAI-compatible endpoint</span>
            <span class="chip-ok"><CircleDot size={11} /> live</span>
          </div>
          <div class="mt-2.5 flex flex-wrap items-center gap-2">
            <code class="rounded-xl border border-line bg-surface2 px-3.5 py-2 font-mono text-[15px] font-medium text-ink">{status.openaiBaseUrl}</code>
            <button class="btn-secondary !h-10" onclick={copyEndpoint}>
              {#if copied}<Check size={15} class="text-ok" /> Copied{:else}<Copy size={15} /> Copy{/if}
            </button>
          </div>
          <p class="mt-3 max-w-xl text-[13px] leading-relaxed text-muted">
            Point coding agents at this URL. Send model <code class="rounded-md bg-surface2 px-1.5 py-0.5 font-mono text-[12px] text-ink2">auto</code>
            for priority fallback, or choose an enabled model from <code class="rounded-md bg-surface2 px-1.5 py-0.5 font-mono text-[12px] text-ink2">/v1/models</code>.
          </p>
        </div>
        <div class="flex flex-col items-end gap-1.5 text-right">
          <div class="text-4xl font-semibold tracking-[-0.04em] num">{status.port}</div>
          <div class="text-[11px] font-medium uppercase tracking-[0.14em] text-muted">port · 127.0.0.1</div>
        </div>
      </div>
    </section>

    <!-- KPI grid -->
    <section class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <div class="card p-5">
        <div class="flex items-center justify-between">
          <span class="eyebrow">Requests</span>
          <Activity size={16} class="text-muted" />
        </div>
        <div class="num mt-3 text-[30px] font-semibold leading-none">{formatNumber(status.totals.requests)}</div>
        <div class="mt-2.5 flex items-center gap-3 text-xs text-muted">
          <span class="inline-flex items-center gap-1"><span class="h-1.5 w-1.5 rounded-full bg-ok"></span>{status.totals.successful} ok</span>
          <span class="inline-flex items-center gap-1"><span class="h-1.5 w-1.5 rounded-full bg-bad"></span>{status.totals.failed} failed</span>
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between">
          <span class="eyebrow">Total tokens</span>
          <Zap size={16} class="text-muted" />
        </div>
        <div class="num mt-3 text-[30px] font-semibold leading-none">{formatCompact(status.totals.totalTokens)}</div>
        <div class="mt-2.5 text-xs text-muted">
          <span class="num">{formatCompact(status.totals.promptTokens)}</span> in · <span class="num">{formatCompact(status.totals.completionTokens)}</span> out
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between">
          <span class="eyebrow">Estimated spend</span>
          <Coins size={16} class="text-muted" />
        </div>
        <div class="num mt-3 text-[30px] font-semibold leading-none">{formatCost(status.totals.costEstimate)}</div>
        <div class="mt-2.5 text-xs text-muted">
          saved <span class="num text-ok">{formatCost(status.totals.cacheSavings)}</span> via cache
        </div>
      </div>

      <div class="card p-5">
        <div class="flex items-center justify-between">
          <span class="eyebrow">Auto candidates</span>
          <Route size={16} class="text-muted" />
        </div>
        <div class="num mt-3 text-[30px] font-semibold leading-none">{status.autoCandidates}</div>
        <div class="mt-2.5 text-xs text-muted">enabled models in fallback order</div>
      </div>
    </section>

    <!-- Cloud sync status -->
    <section class="card p-5">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex min-w-0 items-start gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl {syncStatus?.configured ? 'bg-oksoft text-ok' : 'bg-surface2 text-muted'}">
            {#if syncStatus?.configured}<Cloud size={18} />{:else}<CloudOff size={18} />{/if}
          </div>
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-sm font-semibold tracking-[-0.01em]">Cloud sync</h2>
              {#if syncStatus?.configured}
                <span class="chip-ok"><CircleDot size={11} /> {syncStatus.syncing ? "syncing" : "connected"}</span>
                {#if syncStatus.pendingChanges > 0}
                  <span class="chip-warn">{formatNumber(syncStatus.pendingChanges)} pending</span>
                {/if}
              {:else}
                <span class="chip-neutral">not set up</span>
              {/if}
            </div>
            {#if syncStatus?.configured}
              <div class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
                <span>Last sync: <span class="text-ink2">{syncStatus.lastSyncAt ? formatDate(syncStatus.lastSyncAt) : "not yet"}</span></span>
                {#if syncStatus.session}
                  <span class="inline-flex items-center gap-1"><Users size={12} /> {syncStatus.session.name} · <code class="font-mono text-[11px] tracking-[0.08em] text-ink2">{syncStatus.session.code}</code> · {syncStatus.session.maxDevices} PC limit</span>
                {:else}
                  <span>No active session</span>
                {/if}
              </div>
              {#if syncStatus.lastError}
                <div class="mt-1.5 flex items-center gap-1.5 text-xs text-bad"><TriangleAlert size={12} /> <span class="truncate" title={syncStatus.lastError}>{syncStatus.lastError}</span></div>
              {/if}
            {:else if syncStatus}
              <p class="mt-1 text-xs text-muted">Connect Supabase in Settings to sync config and token totals across your PCs.</p>
            {/if}
          </div>
        </div>
        <div class="flex items-center gap-2">
          {#if syncStatus?.configured}
            <button class="btn-secondary !h-9" onclick={syncNow} disabled={syncing || syncStatus.syncing}>
              <RefreshCw size={14} class={syncing || syncStatus.syncing ? "animate-spin" : ""} />
              {syncing || syncStatus.syncing ? "Syncing…" : "Sync now"}
            </button>
            <button class="btn-secondary !h-9" onclick={() => onNavigate("settings")}>Manage</button>
          {:else}
            <button class="btn-primary !h-9" onclick={() => onNavigate("settings")}>
              <Cloud size={14} /> Set up sync
            </button>
          {/if}
        </div>
      </div>
    </section>

    <div class="grid gap-5 lg:grid-cols-5">
      <!-- Messages -->
      <section class="card p-6 lg:col-span-3">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Conversation volume</h2>
          <span class="eyebrow">lifetime</span>
        </div>
        <div class="mt-4 grid grid-cols-2 gap-px overflow-hidden rounded-xl border border-line bg-line sm:grid-cols-4">
          <div class="bg-surface p-4">
            <MessageSquare size={15} class="text-muted" />
            <div class="num mt-2 text-2xl font-semibold">{formatNumber(status.totals.userMessages)}</div>
            <div class="mt-0.5 text-xs text-muted">User messages</div>
          </div>
          <div class="bg-surface p-4">
            <MessageSquare size={15} class="text-muted" />
            <div class="num mt-2 text-2xl font-semibold">{formatNumber(status.totals.assistantMessages)}</div>
            <div class="mt-0.5 text-xs text-muted">Assistant</div>
          </div>
          <div class="bg-surface p-4">
            <MessageSquare size={15} class="text-muted" />
            <div class="num mt-2 text-2xl font-semibold">{formatNumber(status.totals.systemMessages)}</div>
            <div class="mt-0.5 text-xs text-muted">System</div>
          </div>
          <div class="bg-surface p-4">
            <Wrench size={15} class="text-muted" />
            <div class="num mt-2 text-2xl font-semibold">{formatNumber(status.totals.toolCalls)}</div>
            <div class="mt-0.5 text-xs text-muted">Tool calls</div>
          </div>
        </div>
      </section>

      <!-- Quick actions -->
      <section class="card p-6 lg:col-span-2">
        <h2 class="text-sm font-semibold tracking-[-0.01em]">Next steps</h2>
        <div class="mt-3 space-y-1.5">
          <button class="group flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-ink2 transition hover:bg-surface2 hover:text-ink" onclick={() => onNavigate("providers")}>
            <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-accentsoft text-accent"><KeyRound size={15} /></span>
            <span class="flex-1">Add or manage providers</span>
            <ArrowUpRight size={15} class="text-muted transition group-hover:text-ink" />
          </button>
          <button class="group flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-ink2 transition hover:bg-surface2 hover:text-ink" onclick={() => onNavigate("models")}>
            <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-infosoft text-info"><Route size={15} /></span>
            <span class="flex-1">Enable models & set auto priority</span>
            <ArrowUpRight size={15} class="text-muted transition group-hover:text-ink" />
          </button>
          <button class="group flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-ink2 transition hover:bg-surface2 hover:text-ink" onclick={() => onNavigate("usage")}>
            <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-oksoft text-ok"><ChartColumn size={15} /></span>
            <span class="flex-1">View usage & value analysis</span>
            <ArrowUpRight size={15} class="text-muted transition group-hover:text-ink" />
          </button>
          <button class="group flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-ink2 transition hover:bg-surface2 hover:text-ink" onclick={() => onNavigate("logs")}>
            <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-violetsoft text-violet"><ScrollText size={15} /></span>
            <span class="flex-1">Inspect request logs</span>
            <ArrowUpRight size={15} class="text-muted transition group-hover:text-ink" />
          </button>
        </div>
      </section>
    </div>

    <!-- System strip -->
    <section class="card grid gap-px overflow-hidden bg-line sm:grid-cols-2 lg:grid-cols-4">
      <div class="bg-surface px-5 py-4">
        <div class="flex items-center gap-1.5 eyebrow"><Activity size={12} /> Version</div>
        <div class="mt-1.5 font-mono text-[13px] text-ink2">{status.version}</div>
      </div>
      <div class="bg-surface px-5 py-4">
        <div class="flex items-center gap-1.5 eyebrow"><Database size={12} /> Schema</div>
        <div class="mt-1.5 font-mono text-[13px] text-ink2">v{status.schemaVersion} · SQLite</div>
      </div>
      <div class="bg-surface px-5 py-4">
        <div class="flex items-center gap-1.5 eyebrow"><ShieldCheck size={12} /> Key storage</div>
        <div class="mt-1.5 text-[13px] {status.usingFallbackSecrets ? 'text-warn' : 'text-ok'}">
          {status.usingFallbackSecrets ? "Local fallback file" : "OS keychain"}
        </div>
      </div>
      <div class="bg-surface px-5 py-4">
        <div class="flex items-center gap-1.5 eyebrow"><Database size={12} /> Data directory</div>
        <div class="mt-1.5 truncate font-mono text-[12px] text-ink2" title={status.dataDir}>{status.dataDir}</div>
      </div>
    </section>
  </div>
{:else if loading}
  <div class="card p-10 text-center text-sm text-muted">Loading status…</div>
{/if}
