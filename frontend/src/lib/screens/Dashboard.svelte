<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Status } from "../../../bindings/keyroute/models";
  import { formatCompact, formatCost, formatNumber, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let { onNavigate }: { onNavigate: (tab: string) => void } = $props();
  let status = $state<Status | null>(null);
  let loading = $state(true);
  let copied = $state(false);

  async function refresh() {
    loading = true;
    try {
      status = await AppService.GetStatus();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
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

  onMount(refresh);
</script>

<div class="space-y-6">
  <div class="flex items-center justify-between">
    <div>
      <h1 class="text-2xl font-bold tracking-tight">Dashboard</h1>
      <p class="text-sm text-slate-500 dark:text-slate-400">Local endpoint status and lifetime usage at a glance.</p>
    </div>
    <button class="btn-secondary" onclick={refresh} disabled={loading}>{loading ? "Refreshing…" : "Refresh"}</button>
  </div>

  {#if status}
    <div class="card p-5">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div>
          <div class="label">OpenAI-compatible local endpoint</div>
          <div class="flex items-center gap-2">
            <code class="rounded-lg bg-slate-100 px-3 py-1.5 text-base font-semibold text-indigo-700 dark:bg-slate-800 dark:text-indigo-300">
              {status.openaiBaseUrl}
            </code>
            <button class="btn-secondary" onclick={copyEndpoint}>{copied ? "Copied!" : "Copy"}</button>
          </div>
          <p class="mt-2 text-xs text-slate-500 dark:text-slate-400">
            Point coding agents here. Send model <code class="rounded bg-slate-100 px-1 py-0.5 dark:bg-slate-800">auto</code> to use priority fallback,
            or pick an enabled model ID from <code class="rounded bg-slate-100 px-1 py-0.5 dark:bg-slate-800">/v1/models</code>.
          </p>
        </div>
        <div class="flex items-center gap-2 rounded-full bg-emerald-50 px-3 py-1.5 text-sm font-medium text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300">
          <span class="h-2 w-2 rounded-full bg-emerald-500"></span>
          Server running on port {status.port}
        </div>
      </div>
    </div>

    <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <div class="card p-4">
        <div class="label">Requests</div>
        <div class="text-2xl font-bold">{formatNumber(status.totals.requests)}</div>
        <div class="mt-1 text-xs text-slate-500 dark:text-slate-400">
          {status.totals.successful} ok · {status.totals.failed} failed
        </div>
      </div>
      <div class="card p-4">
        <div class="label">Total tokens</div>
        <div class="text-2xl font-bold">{formatCompact(status.totals.totalTokens)}</div>
        <div class="mt-1 text-xs text-slate-500 dark:text-slate-400">
          {formatCompact(status.totals.promptTokens)} in · {formatCompact(status.totals.completionTokens)} out
        </div>
      </div>
      <div class="card p-4">
        <div class="label">Estimated spend</div>
        <div class="text-2xl font-bold">{formatCost(status.totals.costEstimate)}</div>
        <div class="mt-1 text-xs text-slate-500 dark:text-slate-400">
          {formatCompact(status.totals.cacheReadTokens)} cache-read tokens
        </div>
      </div>
      <div class="card p-4">
        <div class="label">Auto candidates</div>
        <div class="text-2xl font-bold">{status.autoCandidates}</div>
        <div class="mt-1 text-xs text-slate-500 dark:text-slate-400">enabled models in priority order</div>
      </div>
    </div>

    <div class="grid gap-4 md:grid-cols-2">
      <div class="card p-5">
        <h2 class="mb-3 text-sm font-semibold">Messages & tool calls</h2>
        <dl class="grid grid-cols-2 gap-4 text-sm">
          <div><dt class="text-slate-500 dark:text-slate-400">User messages</dt><dd class="text-xl font-semibold">{formatNumber(status.totals.userMessages)}</dd></div>
          <div><dt class="text-slate-500 dark:text-slate-400">Assistant messages</dt><dd class="text-xl font-semibold">{formatNumber(status.totals.assistantMessages)}</dd></div>
          <div><dt class="text-slate-500 dark:text-slate-400">System messages</dt><dd class="text-xl font-semibold">{formatNumber(status.totals.systemMessages)}</dd></div>
          <div><dt class="text-slate-500 dark:text-slate-400">Tool calls</dt><dd class="text-xl font-semibold">{formatNumber(status.totals.toolCalls)}</dd></div>
        </dl>
      </div>
      <div class="card p-5">
        <h2 class="mb-3 text-sm font-semibold">Quick actions</h2>
        <div class="flex flex-col gap-2">
          <button class="btn-secondary justify-start" onclick={() => onNavigate("providers")}>⚿ Add or manage providers</button>
          <button class="btn-secondary justify-start" onclick={() => onNavigate("models")}>⇅ Enable models & set auto priority</button>
          <button class="btn-secondary justify-start" onclick={() => onNavigate("usage")}>▤ View usage & value analysis</button>
        </div>
      </div>
    </div>

    <div class="card p-5">
      <h2 class="mb-3 text-sm font-semibold">System</h2>
      <dl class="grid gap-3 text-sm sm:grid-cols-2">
        <div><dt class="text-slate-500 dark:text-slate-400">Version</dt><dd class="font-mono">{status.version}</dd></div>
        <div><dt class="text-slate-500 dark:text-slate-400">Schema version</dt><dd class="font-mono">{status.schemaVersion}</dd></div>
        <div class="sm:col-span-2"><dt class="text-slate-500 dark:text-slate-400">Database</dt><dd class="break-all font-mono">{status.database}</dd></div>
        <div class="sm:col-span-2">
          <dt class="text-slate-500 dark:text-slate-400">API key storage</dt>
          <dd class="{status.usingFallbackSecrets ? 'text-amber-600 dark:text-amber-400' : 'text-emerald-600 dark:text-emerald-400'}">
            {status.usingFallbackSecrets ? "Local fallback file in use (OS keychain unavailable)" : "OS keychain when available, local fallback otherwise"}
          </dd>
        </div>
      </dl>
    </div>
  {:else if loading}
    <div class="card p-8 text-center text-sm text-slate-500">Loading status…</div>
  {/if}
</div>
