<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { UsageSummary } from "../../../bindings/keyroute/models";
  import { formatCompact, formatCost, formatDate, formatNumber, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let summary = $state<UsageSummary | null>(null);
  let loading = $state(true);

  async function load() {
    loading = true;
    try {
      summary = await AppService.GetUsageSummary();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  let maxDayTokens = $derived(
    Math.max(1, ...(summary?.byDay ?? []).map((d) => d.totalTokens || 0))
  );
</script>

<div class="space-y-6">
  <div class="flex items-center justify-between">
    <div>
      <h1 class="text-2xl font-bold tracking-tight">Usage & Value</h1>
      <p class="text-sm text-slate-500 dark:text-slate-400">Lifetime tokens, messages, tool calls, spend and provider value analysis.</p>
    </div>
    <button class="btn-secondary" onclick={load} disabled={loading}>{loading ? "Refreshing…" : "Refresh"}</button>
  </div>

  {#if summary}
    <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <div class="card p-4">
        <div class="label">Input tokens</div>
        <div class="text-2xl font-bold">{formatCompact(summary.totals.promptTokens)}</div>
        <div class="mt-1 text-xs text-slate-500">{formatNumber(summary.totals.promptTokens)} total</div>
      </div>
      <div class="card p-4">
        <div class="label">Output tokens</div>
        <div class="text-2xl font-bold">{formatCompact(summary.totals.completionTokens)}</div>
        <div class="mt-1 text-xs text-slate-500">{formatNumber(summary.totals.completionTokens)} total</div>
      </div>
      <div class="card p-4">
        <div class="label">Cache tokens (read / write)</div>
        <div class="text-2xl font-bold">{formatCompact(summary.totals.cacheReadTokens)}</div>
        <div class="mt-1 text-xs text-slate-500">
          {formatNumber(summary.totals.cacheWriteTokens)} write · saved {formatCost(summary.totals.cacheSavings)}
        </div>
      </div>
      <div class="card p-4">
        <div class="label">Estimated total spend</div>
        <div class="text-2xl font-bold">{formatCost(summary.totals.costEstimate)}</div>
        <div class="mt-1 text-xs text-slate-500">{summary.totals.requests} requests · {summary.totals.toolCalls} tool calls</div>
      </div>
    </div>

    <div class="card p-5">
      <h2 class="mb-3 text-sm font-semibold">Token activity — last 30 days</h2>
      {#if (summary.byDay ?? []).length === 0}
        <p class="py-8 text-center text-sm text-slate-500">No usage recorded yet.</p>
      {:else}
        <div class="flex h-40 items-end gap-1">
          {#each summary.byDay ?? [] as d (d.day)}
            <div class="group relative flex flex-1 flex-col items-center justify-end" title={`${d.day}: ${formatNumber(d.totalTokens)} tokens, ${d.requests} requests`}>
              <div class="w-full rounded-t bg-indigo-500/80 transition group-hover:bg-indigo-600" style="height: {Math.max(2, Math.round(((d.totalTokens || 0) / maxDayTokens) * 140))}px"></div>
            </div>
          {/each}
        </div>
        <div class="mt-2 flex justify-between text-[10px] text-slate-400">
          <span>{(summary.byDay ?? [])[0]?.day}</span>
          <span>{(summary.byDay ?? [])[(summary.byDay ?? []).length - 1]?.day}</span>
        </div>
      {/if}
    </div>

    <div class="card overflow-hidden">
      <div class="border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <h2 class="text-sm font-semibold">Provider value analysis</h2>
        <p class="text-xs text-slate-500 dark:text-slate-400">Credits entered manually vs estimated spend. Tokens per dollar shows value delivered per unit of credit.</p>
      </div>
      <div class="overflow-x-auto">
        <table class="w-full">
          <thead class="border-b border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-900/60">
            <tr>
              <th class="th">Provider</th>
              <th class="th text-right">Requests</th>
              <th class="th text-right">Tokens</th>
              <th class="th text-right">Cache read</th>
              <th class="th text-right">Hit rate</th>
              <th class="th text-right">Cache saved</th>
              <th class="th text-right">Credits</th>
              <th class="th text-right">Spent est.</th>
              <th class="th text-right">Remaining</th>
              <th class="th text-right">Tokens / $</th>
            </tr>
          </thead>
          <tbody>
            {#each summary.byProvider ?? [] as p (p.providerId)}
              <tr class="border-b border-slate-100 last:border-0 dark:border-slate-800/60">
                <td class="td font-medium">{p.providerName}</td>
                <td class="td text-right">{formatNumber(p.requests)}</td>
                <td class="td text-right">{formatCompact(p.totalTokens)}</td>
                <td class="td text-right">{formatCompact(p.cacheReadTokens)}</td>
                <td class="td text-right">{p.cacheHitRate > 0 ? (p.cacheHitRate * 100).toFixed(1) + "%" : "—"}</td>
                <td class="td text-right">{formatCost(p.cacheSavings)}</td>
                <td class="td text-right">{formatCost(p.credits)}</td>
                <td class="td text-right">{formatCost(p.costEstimate)}</td>
                <td class="td text-right {p.remainingEstimate < 0 ? 'text-red-600 dark:text-red-400' : ''}">{formatCost(p.remainingEstimate)}</td>
                <td class="td text-right">{formatNumber(Math.round(p.tokensPerDollar))}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    <div class="grid gap-4 lg:grid-cols-2">
      <div class="card overflow-hidden">
        <div class="border-b border-slate-200 px-5 py-4 dark:border-slate-800">
          <h2 class="text-sm font-semibold">Usage by model</h2>
        </div>
        <div class="max-h-80 overflow-y-auto">
          <table class="w-full">
            <thead class="border-b border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-900/60">
              <tr><th class="th">Model</th><th class="th text-right">Req</th><th class="th text-right">Tokens</th><th class="th text-right">Cost</th></tr>
            </thead>
            <tbody>
              {#each summary.byModel ?? [] as m (m.modelId + m.modelName + m.providerName)}
                <tr class="border-b border-slate-100 last:border-0 dark:border-slate-800/60">
                  <td class="td">
                    <div class="font-mono text-xs">{m.modelName}</div>
                    <div class="text-[11px] text-slate-500">{m.providerName}</div>
                  </td>
                  <td class="td text-right">{formatNumber(m.requests)}</td>
                  <td class="td text-right">{formatCompact(m.totalTokens)}</td>
                  <td class="td text-right">{formatCost(m.costEstimate)}</td>
                </tr>
              {/each}
              {#if (summary.byModel ?? []).length === 0}
                <tr><td class="td text-center text-slate-500" colspan="4">No data yet.</td></tr>
              {/if}
            </tbody>
          </table>
        </div>
      </div>

      <div class="card overflow-hidden">
        <div class="border-b border-slate-200 px-5 py-4 dark:border-slate-800">
          <h2 class="text-sm font-semibold">Message breakdown (lifetime)</h2>
        </div>
        <dl class="grid grid-cols-2 gap-4 p-5 text-sm">
          <div><dt class="text-slate-500">User messages</dt><dd class="text-2xl font-semibold">{formatNumber(summary.totals.userMessages)}</dd></div>
          <div><dt class="text-slate-500">Assistant messages</dt><dd class="text-2xl font-semibold">{formatNumber(summary.totals.assistantMessages)}</dd></div>
          <div><dt class="text-slate-500">System messages</dt><dd class="text-2xl font-semibold">{formatNumber(summary.totals.systemMessages)}</dd></div>
          <div><dt class="text-slate-500">Tool calls</dt><dd class="text-2xl font-semibold">{formatNumber(summary.totals.toolCalls)}</dd></div>
          <div><dt class="text-slate-500">Reasoning tokens</dt><dd class="text-2xl font-semibold">{formatCompact(summary.totals.reasoningTokens)}</dd></div>
          <div><dt class="text-slate-500">Total tokens</dt><dd class="text-2xl font-semibold">{formatCompact(summary.totals.totalTokens)}</dd></div>
        </dl>
      </div>
    </div>

    <div class="card overflow-hidden">
      <div class="border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <h2 class="text-sm font-semibold">Recent requests</h2>
      </div>
      <div class="overflow-x-auto">
        <table class="w-full">
          <thead class="border-b border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-900/60">
            <tr>
              <th class="th">Time</th><th class="th">Requested</th><th class="th">Routed to</th>
              <th class="th text-right">In</th><th class="th text-right">Out</th><th class="th text-right">Cache</th>
              <th class="th text-right">Cost</th><th class="th">Status</th>
            </tr>
          </thead>
          <tbody>
            {#each (summary.recent ?? []).slice(0, 15) as e (e.id)}
              <tr class="border-b border-slate-100 last:border-0 dark:border-slate-800/60">
                <td class="td whitespace-nowrap text-xs text-slate-500">{formatDate(e.createdAt)}</td>
                <td class="td font-mono text-xs">{e.requestedModel || "auto"}</td>
                <td class="td text-xs">
                  {#if e.modelName}
                    <span class="font-mono">{e.modelName}</span>
                    <span class="text-slate-500"> · {e.providerName}</span>
                  {:else}
                    <span class="text-slate-400">—</span>
                  {/if}
                </td>
                <td class="td text-right">{formatNumber(e.promptTokens)}</td>
                <td class="td text-right">{formatNumber(e.completionTokens)}</td>
                <td class="td text-right">{formatNumber(e.cacheReadTokens)}</td>
                <td class="td text-right">{formatCost(e.costEstimate, e.currency)}</td>
                <td class="td">
                  {#if e.status === "success"}
                    <span class="badge bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300">ok</span>
                  {:else}
                    <span class="badge bg-red-100 text-red-700 dark:bg-red-950/60 dark:text-red-300">{e.errorCode || e.status || "error"}</span>
                  {/if}
                </td>
              </tr>
            {/each}
            {#if (summary.recent ?? []).length === 0}
              <tr><td class="td text-center text-slate-500" colspan="8">No requests yet. Point a client at your local endpoint to see usage here.</td></tr>
            {/if}
          </tbody>
        </table>
      </div>
    </div>
  {:else if loading}
    <div class="card p-8 text-center text-sm text-slate-500">Loading usage…</div>
  {/if}
</div>
