<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { UsageEvent, RoutingAttempt } from "../../../bindings/keyroute/internal/store/models";
  import { formatDate, formatNumber, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let events = $state<UsageEvent[]>([]);
  let loading = $state(true);
  let expanded = $state<string>("");
  let attempts = $state<Record<string, RoutingAttempt[]>>({});
  let onlyProblems = $state(false);

  async function load() {
    loading = true;
    try {
      events = (await AppService.ListUsageEvents(200)) ?? [];
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  let filtered = $derived(onlyProblems ? events.filter((e) => e.status !== "success" || e.streamError) : events);

  async function toggleAttempts(requestId: string) {
    if (expanded === requestId) {
      expanded = "";
      return;
    }
    expanded = requestId;
    if (!attempts[requestId]) {
      try {
        const list = (await AppService.GetRoutingAttempts(requestId)) ?? [];
        attempts = { ...attempts, [requestId]: list };
      } catch (e) {
        toasts.error(errorMessage(e));
      }
    }
  }
</script>

<div class="space-y-6">
  <div class="flex items-center justify-between">
    <div>
      <h1 class="text-2xl font-bold tracking-tight">Request Logs</h1>
      <p class="text-sm text-slate-500 dark:text-slate-400">Every proxied request with routing attempts and errors. Bodies and API keys are never logged.</p>
    </div>
    <div class="flex items-center gap-3">
      <label class="flex items-center gap-2 text-sm">
        <input type="checkbox" bind:checked={onlyProblems} /> Problems only
      </label>
      <button class="btn-secondary" onclick={load} disabled={loading}>{loading ? "Refreshing…" : "Refresh"}</button>
    </div>
  </div>

  {#if loading && events.length === 0}
    <div class="card p-8 text-center text-sm text-slate-500">Loading logs…</div>
  {:else if filtered.length === 0}
    <div class="card p-10 text-center text-sm text-slate-500">No request logs yet.</div>
  {:else}
    <div class="space-y-2">
      {#each filtered as e (e.id)}
        <div class="card overflow-hidden">
          <button class="flex w-full items-center gap-4 px-4 py-3 text-left hover:bg-slate-50 dark:hover:bg-slate-800/40" onclick={() => toggleAttempts(e.requestId)}>
            <span class="w-5 text-slate-400">{expanded === e.requestId ? "▾" : "▸"}</span>
            <span class="w-40 shrink-0 text-xs text-slate-500">{formatDate(e.createdAt)}</span>
            <span class="w-24 shrink-0">
              {#if e.status === "success"}
                <span class="badge bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300">success</span>
              {:else}
                <span class="badge bg-red-100 text-red-700 dark:bg-red-950/60 dark:text-red-300">error</span>
              {/if}
            </span>
            <span class="min-w-0 flex-1 truncate font-mono text-xs">
              {e.requestedModel || "auto"} → {e.modelName || "none"} {e.providerName ? `(${e.providerName})` : ""}
            </span>
            <span class="shrink-0 text-xs text-slate-500">
              {e.stream ? "stream" : "json"} · {formatNumber(e.totalTokens)} tok · {e.durationMs} ms
            </span>
          </button>
          {#if expanded === e.requestId}
            <div class="border-t border-slate-200 bg-slate-50/60 px-5 py-4 text-xs dark:border-slate-800 dark:bg-slate-900/40">
              <div class="grid gap-2 sm:grid-cols-3">
                <div><span class="text-slate-500">Request ID:</span> <span class="font-mono">{e.requestId}</span></div>
                <div><span class="text-slate-500">Endpoint:</span> <span class="font-mono">{e.endpoint}</span></div>
                <div><span class="text-slate-500">Status code:</span> {e.errorCode || "200"}</div>
                <div><span class="text-slate-500">Prompt tokens:</span> {formatNumber(e.promptTokens)}</div>
                <div><span class="text-slate-500">Completion tokens:</span> {formatNumber(e.completionTokens)}</div>
                <div><span class="text-slate-500">Cache read/write:</span> {formatNumber(e.cacheReadTokens)} / {formatNumber(e.cacheWriteTokens)}</div>
                <div><span class="text-slate-500">User messages:</span> {e.userMessages}</div>
                <div><span class="text-slate-500">Assistant messages:</span> {e.assistantMessages}</div>
                <div><span class="text-slate-500">Tool calls:</span> {e.toolCalls}</div>
              </div>
              {#if e.errorMessage}
                <div class="mt-3 rounded-lg border border-red-200 bg-red-50 p-2 text-red-700 dark:border-red-900/60 dark:bg-red-950/40 dark:text-red-300">
                  {e.errorMessage}
                </div>
              {/if}
              {#if e.streamError}
                <div class="mt-3 rounded-lg border border-amber-200 bg-amber-50 p-2 text-amber-800 dark:border-amber-900/60 dark:bg-amber-950/40 dark:text-amber-300">
                  Stream error: {e.streamError}
                </div>
              {/if}
              <div class="mt-4">
                <div class="mb-2 font-semibold">Routing attempts</div>
                {#if (attempts[e.requestId] ?? []).length === 0}
                  <p class="text-slate-500">No routing attempts recorded for this request.</p>
                {:else}
                  <table class="w-full">
                    <thead>
                      <tr>
                        <th class="th">#</th><th class="th">Provider</th><th class="th">Model</th>
                        <th class="th">Status</th><th class="th">HTTP</th><th class="th">Duration</th><th class="th">Error</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each attempts[e.requestId] as a (a.id)}
                        <tr class="border-t border-slate-200 dark:border-slate-800">
                          <td class="px-4 py-2">{a.attemptIndex}</td>
                          <td class="px-4 py-2">{a.providerName}</td>
                          <td class="px-4 py-2 font-mono">{a.modelName}</td>
                          <td class="px-4 py-2">
                            {#if a.status === "success"}
                              <span class="text-emerald-600 dark:text-emerald-400">success</span>
                            {:else}
                              <span class="text-red-600 dark:text-red-400">error</span>
                            {/if}
                          </td>
                          <td class="px-4 py-2">{a.httpStatus || "—"}</td>
                          <td class="px-4 py-2">{a.durationMs} ms</td>
                          <td class="px-4 py-2 text-red-600 dark:text-red-400">{a.error || "—"}</td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                {/if}
              </div>
            </div>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>
