<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { UsageEvent, RoutingAttempt, RequestLogPage } from "../../../bindings/keyroute/internal/store/models";
  import PageHeader from "../components/PageHeader.svelte";
  import {
    RefreshCw, ChevronRight, ChevronDown, ScrollText, TriangleAlert, ArrowRight,
    CircleCheck, CircleX, Clock, Hash, LoaderCircle,
  } from "lucide-svelte";
  import { formatDate, formatNumber, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  const PAGE_SIZE = 50;

  let events = $state<UsageEvent[]>([]);
  let loading = $state(true);
  let loadingMore = $state(false);
  let nextCursor = $state(0);
  let hasMore = $state(false);
  let expanded = $state<string>("");
  let attempts = $state<Record<string, RoutingAttempt[]>>({});
  let onlyProblems = $state(false);

  async function load() {
    loading = true;
    try {
      const page: RequestLogPage = await AppService.ListRequestLogs(0, PAGE_SIZE);
      events = page.items ?? [];
      nextCursor = page.nextCursor ?? 0;
      hasMore = page.hasMore ?? false;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  async function loadMore() {
    if (!hasMore || loadingMore || nextCursor <= 0) return;
    loadingMore = true;
    try {
      const page: RequestLogPage = await AppService.ListRequestLogs(nextCursor, PAGE_SIZE);
      events = [...events, ...(page.items ?? [])];
      nextCursor = page.nextCursor ?? 0;
      hasMore = page.hasMore ?? false;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loadingMore = false;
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

<PageHeader eyebrow="Insights" title="Request Logs" subtitle="Newest first. A rolling 500-request history is kept — older logs are deleted automatically, while lifetime analytics keep everything. Prompt bodies and API keys are never logged.">
  {#snippet actions()}
    <label class="flex cursor-pointer items-center gap-2 rounded-xl border border-line bg-surface px-3.5 py-2 text-[13px] font-medium text-ink2 transition hover:border-linestrong">
      <input type="checkbox" class="accent-accent" bind:checked={onlyProblems} /> Problems only
    </label>
    <button class="btn-secondary" onclick={load} disabled={loading}>
      <RefreshCw size={15} class={loading ? "animate-spin" : ""} /> Refresh
    </button>
  {/snippet}
</PageHeader>

{#if loading && events.length === 0}
  <div class="card p-10 text-center text-sm text-muted">Loading logs…</div>
{:else if filtered.length === 0}
  <div class="card flex flex-col items-center px-8 py-16 text-center">
    <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-violetsoft text-violet"><ScrollText size={22} /></div>
    <h2 class="mt-4 text-base font-semibold">No request logs{onlyProblems ? " with problems" : ""} yet</h2>
    <p class="mt-1 max-w-sm text-sm text-muted">Requests sent through your local endpoint will appear here with token usage and per-model fallback attempts.</p>
  </div>
{:else}
  <div class="space-y-2">
    {#each filtered as e (e.id)}
      {@const isOpen = expanded === e.requestId}
      {@const hasProblem = e.status !== "success" || !!e.streamError}
      <div class="card overflow-hidden transition {isOpen ? 'border-linestrong' : ''}">
        <button class="flex w-full items-center gap-3.5 px-4 py-3 text-left transition hover:bg-surface2/50" onclick={() => toggleAttempts(e.requestId)} aria-expanded={isOpen}>
          {#if isOpen}<ChevronDown size={15} class="shrink-0 text-muted" />{:else}<ChevronRight size={15} class="shrink-0 text-muted" />{/if}
          <span class="shrink-0">
            {#if hasProblem}
              <span class="chip-bad"><CircleX size={11} />error</span>
            {:else}
              <span class="chip-ok"><CircleCheck size={11} />ok</span>
            {/if}
          </span>
          <span class="min-w-0 flex-1 truncate text-[13px]">
            <span class="font-mono text-[12px] text-ink2">{e.requestedModel || "auto"}</span>
            <ArrowRight size={12} class="mx-1 inline text-muted" />
            <span class="font-mono text-[12px]">{e.modelName || "none"}</span>
            {#if e.providerName}<span class="text-muted"> · {e.providerName}</span>{/if}
          </span>
          <span class="hidden shrink-0 items-center gap-1 font-mono text-[11px] text-muted sm:inline-flex">
            {#if e.stream}stream{:else}json{/if}
          </span>
          <span class="num hidden w-20 shrink-0 text-right text-xs text-muted md:inline">{formatNumber(e.totalTokens)} tok</span>
          <span class="num hidden w-16 shrink-0 items-center justify-end gap-1 text-right text-xs text-muted lg:inline-flex">
            <Clock size={11} />{e.durationMs} ms
          </span>
          <span class="hidden w-36 shrink-0 text-right text-[11px] text-muted xl:inline">{formatDate(e.createdAt)}</span>
        </button>

        {#if isOpen}
          <div class="border-t border-line bg-surface2/40 px-5 py-5">
            <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow flex items-center gap-1"><Hash size={11} /> Request ID</div>
                <div class="mt-1 truncate font-mono text-[12px] text-ink2" title={e.requestId}>{e.requestId}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Endpoint</div>
                <div class="mt-1 font-mono text-[12px] text-ink2">{e.endpoint}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Status code</div>
                <div class="mt-1 font-mono text-[12px] text-ink2">{e.errorCode || "200"}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Tool calls</div>
                <div class="num mt-1 text-[12px] text-ink2">{e.toolCalls}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Prompt tokens</div>
                <div class="num mt-1 text-[12px] text-ink2">{formatNumber(e.promptTokens)}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Completion tokens</div>
                <div class="num mt-1 text-[12px] text-ink2">{formatNumber(e.completionTokens)}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Cache read / write</div>
                <div class="num mt-1 text-[12px] text-ink2">{formatNumber(e.cacheReadTokens)} / {formatNumber(e.cacheWriteTokens)}</div>
              </div>
              <div class="rounded-xl border border-line bg-surface p-3">
                <div class="eyebrow">Messages u/a/s</div>
                <div class="num mt-1 text-[12px] text-ink2">{e.userMessages} / {e.assistantMessages} / {e.systemMessages}</div>
              </div>
            </div>

            {#if e.errorMessage}
              <div class="mt-4 flex items-start gap-2.5 rounded-xl border border-bad/25 bg-badsoft px-3.5 py-3 text-[13px] text-bad">
                <TriangleAlert size={16} class="mt-0.5 shrink-0" />
                <span class="break-words">{e.errorMessage}</span>
              </div>
            {/if}
            {#if e.streamError}
              <div class="mt-3 flex items-start gap-2.5 rounded-xl border border-warn/25 bg-warnsoft px-3.5 py-3 text-[13px] text-warn">
                <TriangleAlert size={16} class="mt-0.5 shrink-0" />
                <span class="break-words">Stream error: {e.streamError}</span>
              </div>
            {/if}

            <div class="mt-5">
              <div class="eyebrow mb-2.5">Routing attempts</div>
              {#if (attempts[e.requestId] ?? []).length === 0}
                <p class="rounded-xl border border-dashed border-line px-4 py-5 text-center text-xs text-muted">No routing attempts recorded for this request.</p>
              {:else}
                <div class="overflow-hidden rounded-xl border border-line bg-surface">
                  <table class="w-full">
                    <thead class="border-b border-line bg-surface2/60">
                      <tr>
                        <th class="th w-10">#</th><th class="th">Provider</th><th class="th">Model</th>
                        <th class="th">Status</th><th class="th">Action</th><th class="th">HTTP</th><th class="th">Wait</th><th class="th">Duration</th><th class="th">Error</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each attempts[e.requestId] as a (a.id)}
                        <tr class="border-b border-line/60 last:border-0">
                          <td class="td num text-xs text-muted">{a.attemptIndex}</td>
                          <td class="td text-[13px]">{a.providerName}</td>
                          <td class="td font-mono text-xs">{a.modelName}</td>
                          <td class="td">
                            {#if a.status === "success"}
                              <span class="chip-ok">success</span>
                            {:else}
                              <span class="chip-bad">{a.errorKind || "error"}</span>
                            {/if}
                          </td>
                          <td class="td text-xs">
                            {#if a.action === "retry_same"}
                              <span class="chip-warn">retry same</span>
                            {:else if a.action === "wait_network"}
                              <span class="chip-warn">wait network</span>
                            {:else if a.action === "pinned_error"}
                              <span class="chip-bad">pinned</span>
                            {:else if a.action === "auto_disable"}
                              <span class="chip-bad">auto-disabled</span>
                            {:else if a.action === "aborted"}
                              <span class="chip-bad">aborted</span>
                            {:else if a.action === "stream_error"}
                              <span class="chip-bad">stream error</span>
                            {:else if a.action === "fallback"}
                              <span class="chip-neutral">fallback</span>
                            {:else}
                              <span class="text-muted">—</span>
                            {/if}
                          </td>
                          <td class="td num text-xs">{a.httpStatus || "—"}</td>
                          <td class="td num text-xs">{a.waitMs ? `${(a.waitMs / 1000).toFixed(0)}s` : "—"}</td>
                          <td class="td num text-xs">{a.durationMs} ms</td>
                          <td class="td text-xs text-bad">{a.error || "—"}</td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              {/if}
            </div>
          </div>
        {/if}
      </div>
    {/each}
  </div>

  <div class="mt-5 flex flex-col items-center gap-2">
    {#if hasMore}
      <button class="btn-secondary" onclick={loadMore} disabled={loadingMore}>
        {#if loadingMore}<LoaderCircle size={15} class="animate-spin" />{:else}<ChevronDown size={15} />{/if}
        {loadingMore ? "Loading…" : "Load older logs"}
      </button>
      <span class="text-[11px] text-muted">Showing {events.length} loaded entries</span>
    {:else}
      <span class="text-[11px] text-muted">End of history · {events.length} loaded</span>
    {/if}
  </div>
{/if}
