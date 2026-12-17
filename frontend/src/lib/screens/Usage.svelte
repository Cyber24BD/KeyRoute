<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { UsageSummary, APIKeyUsageRow } from "../../../bindings/keyroute/models";
  import PageHeader from "../components/PageHeader.svelte";
  import {
    RefreshCw, ArrowDownToLine, ArrowUpFromLine, Database, Coins, MessageSquare, Wrench,
    Brain, BarChart3, TrendingUp, Wallet, Layers, KeyRound,
  } from "lucide-svelte";
  import { formatCompact, formatCost, formatDate, formatNumber, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let summary = $state<UsageSummary | null>(null);
  let keyUsage = $state<APIKeyUsageRow[]>([]);
  let loading = $state(true);

  async function load() {
    loading = true;
    try {
      summary = await AppService.GetUsageSummary();
      keyUsage = (await AppService.GetAPIKeyUsage()) ?? [];
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  let byDay = $derived(summary?.byDay ?? []);
  let hasDayActivity = $derived(byDay.some((d) => d.requests > 0 || (d.totalTokens ?? 0) > 0));
  let maxDayTokens = $derived(Math.max(1, ...byDay.map((d) => d.totalTokens || 0)));
  let midDayLabel = $derived(byDay.length > 0 ? byDay[Math.floor((byDay.length - 1) / 2)].day : "");
  let maxProviderTokens = $derived(Math.max(1, ...(summary?.byProvider ?? []).map((p) => p.totalTokens || 0)));
  let topModels = $derived([...(summary?.byModel ?? [])].slice(0, 6));
  let maxModelTokens = $derived(Math.max(1, ...topModels.map((m) => m.totalTokens || 0)));

  function spentPercent(credits: number, spent: number): number {
    if (credits <= 0) return 0;
    return Math.min(100, Math.max(0, Math.round((spent / credits) * 100)));
  }
</script>

<PageHeader eyebrow="Insights" title="Usage & Value" subtitle="Lifetime tokens, messages, tool calls, and how much value each provider delivers for the credits you put in.">
  {#snippet actions()}
    <button class="btn-secondary" onclick={load} disabled={loading}>
      <RefreshCw size={15} class={loading ? "animate-spin" : ""} /> Refresh
    </button>
  {/snippet}
</PageHeader>

{#if summary}
  <div class="space-y-5">
    <!-- Token KPIs -->
    <section class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <div class="card p-5">
        <div class="flex items-center justify-between"><span class="eyebrow">Input tokens</span><ArrowDownToLine size={16} class="text-muted" /></div>
        <div class="num mt-3 text-[28px] font-semibold leading-none">{formatCompact(summary.totals.promptTokens)}</div>
        <div class="mt-2 text-xs text-muted num">{formatNumber(summary.totals.promptTokens)} total</div>
      </div>
      <div class="card p-5">
        <div class="flex items-center justify-between"><span class="eyebrow">Output tokens</span><ArrowUpFromLine size={16} class="text-muted" /></div>
        <div class="num mt-3 text-[28px] font-semibold leading-none">{formatCompact(summary.totals.completionTokens)}</div>
        <div class="mt-2 text-xs text-muted num">{formatNumber(summary.totals.completionTokens)} total</div>
      </div>
      <div class="card p-5">
        <div class="flex items-center justify-between"><span class="eyebrow">Cache read</span><Database size={16} class="text-muted" /></div>
        <div class="num mt-3 text-[28px] font-semibold leading-none">{formatCompact(summary.totals.cacheReadTokens)}</div>
        <div class="mt-2 text-xs text-muted">
          <span class="num">{formatNumber(summary.totals.cacheWriteTokens)}</span> write · saved <span class="num text-ok">{formatCost(summary.totals.cacheSavings)}</span>
        </div>
      </div>
      <div class="card p-5">
        <div class="flex items-center justify-between"><span class="eyebrow">Estimated spend</span><Coins size={16} class="text-muted" /></div>
        <div class="num mt-3 text-[28px] font-semibold leading-none">{formatCost(summary.totals.costEstimate)}</div>
        <div class="mt-2 text-xs text-muted num">{summary.totals.requests} requests · {summary.totals.toolCalls} tool calls</div>
      </div>
    </section>

    <div class="grid gap-5 lg:grid-cols-5">
      <!-- Activity chart -->
      <section class="card p-6 lg:col-span-3">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-2">
            <BarChart3 size={16} class="text-muted" />
            <h2 class="text-sm font-semibold tracking-[-0.01em]">Token activity</h2>
          </div>
          <span class="eyebrow">last 30 days</span>
        </div>
        {#if byDay.length === 0 || !hasDayActivity}
          <div class="flex h-44 flex-col items-center justify-center gap-2 text-sm text-muted">
            <BarChart3 size={22} class="text-muted/50" />
            No usage recorded in the last 30 days.
          </div>
        {:else}
          <div class="relative mt-5 h-44 overflow-hidden rounded-xl border border-line bg-surface2/40 px-3 pb-3 pt-4">
            <div class="pointer-events-none absolute inset-x-3 bottom-3 top-4 flex flex-col justify-between" aria-hidden="true">
              {#each [0, 1, 2, 3] as i (i)}
                <div class="h-px w-full bg-line/50"></div>
              {/each}
            </div>
            <div class="relative flex h-full items-end gap-[3px]">
              {#each byDay as d (d.day)}
                {@const tokens = d.totalTokens || 0}
                <div
                  class="group relative flex h-full min-w-0 flex-1 items-end justify-center"
                  title={`${d.day} — ${formatNumber(tokens)} tokens, ${d.requests} requests, ${formatCost(d.cost)}`}
                >
                  {#if tokens > 0}
                    <div
                      class="w-full max-w-[26px] rounded-t-[3px] bg-accent/80 transition group-hover:bg-accent"
                      style="height: {Math.max(3, Math.round((tokens / maxDayTokens) * 100))}%"
                    ></div>
                  {/if}
                </div>
              {/each}
            </div>
          </div>
          <div class="mt-2 flex justify-between px-1 text-[11px] text-muted">
            <span>{byDay[0]?.day}</span>
            <span>{midDayLabel}</span>
            <span>{byDay[byDay.length - 1]?.day}</span>
          </div>
        {/if}
      </section>

      <!-- Message breakdown -->
      <section class="card p-6 lg:col-span-2">
        <div class="flex items-center gap-2">
          <MessageSquare size={16} class="text-muted" />
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Message breakdown</h2>
        </div>
        <dl class="mt-4 space-y-3.5">
          <div class="flex items-center justify-between">
            <dt class="text-[13px] text-muted">User messages</dt>
            <dd class="num text-lg font-semibold">{formatNumber(summary.totals.userMessages)}</dd>
          </div>
          <div class="h-px bg-line"></div>
          <div class="flex items-center justify-between">
            <dt class="text-[13px] text-muted">Assistant messages</dt>
            <dd class="num text-lg font-semibold">{formatNumber(summary.totals.assistantMessages)}</dd>
          </div>
          <div class="h-px bg-line"></div>
          <div class="flex items-center justify-between">
            <dt class="text-[13px] text-muted">System messages</dt>
            <dd class="num text-lg font-semibold">{formatNumber(summary.totals.systemMessages)}</dd>
          </div>
          <div class="h-px bg-line"></div>
          <div class="flex items-center justify-between">
            <dt class="flex items-center gap-1.5 text-[13px] text-muted"><Wrench size={13} /> Tool calls</dt>
            <dd class="num text-lg font-semibold">{formatNumber(summary.totals.toolCalls)}</dd>
          </div>
          <div class="h-px bg-line"></div>
          <div class="flex items-center justify-between">
            <dt class="flex items-center gap-1.5 text-[13px] text-muted"><Brain size={13} /> Reasoning tokens</dt>
            <dd class="num text-lg font-semibold">{formatCompact(summary.totals.reasoningTokens)}</dd>
          </div>
        </dl>
      </section>
    </div>

    <!-- Provider value analysis -->
    <section>
      <div class="mb-4 flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[8px] bg-accentsoft text-accent"><TrendingUp size={17} /></div>
        <div>
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Provider value analysis</h2>
          <p class="mt-0.5 text-xs text-muted">Credits entered manually vs estimated spend. Tokens / $ shows what each provider returns per unit of credit.</p>
        </div>
      </div>

      {#if (summary.byProvider ?? []).length === 0}
        <div class="card p-10 text-center text-sm text-muted">Add providers and credits to see value analysis.</div>
      {:else}
        <div class="grid gap-4 md:grid-cols-2">
          {#each summary.byProvider ?? [] as p (p.providerId)}
            {@const pct = spentPercent(p.credits, p.costEstimate)}
            {@const over = p.credits > 0 && p.remainingEstimate < 0}
            <article class="card flex flex-col p-5">
              <!-- Header -->
              <div class="flex items-start justify-between gap-3">
                <div class="min-w-0">
                  <h3 class="truncate text-[15px] font-semibold tracking-[-0.01em]">{p.providerName}</h3>
                  <div class="mt-0.5 text-xs text-muted">
                    <span class="num">{formatNumber(p.requests)}</span> requests · <span class="num">{formatNumber(p.toolCalls ?? 0)}</span> tool calls
                  </div>
                </div>
                <div class="shrink-0 text-right">
                  <div class="eyebrow">Tokens / $</div>
                  <div class="num mt-1 text-xl font-semibold leading-none">
                    {p.tokensPerDollar > 0 ? formatNumber(Math.round(p.tokensPerDollar)) : "—"}
                  </div>
                </div>
              </div>

              <!-- Credits & spend -->
              {#if p.credits > 0}
                <div class="mt-4">
                  <div class="flex items-baseline justify-between gap-2 text-xs">
                    <span class="text-muted">Spent est. <span class="num font-medium text-ink2">{formatCost(p.costEstimate)}</span></span>
                    <span class="text-muted">of <span class="num font-medium text-ink2">{formatCost(p.credits)}</span> credits</span>
                  </div>
                  <div class="mt-1.5 h-2 overflow-hidden rounded-full bg-surface2">
                    <div
                      class="h-full rounded-full transition-all {over ? 'bg-bad' : pct >= 80 ? 'bg-warn' : 'bg-ok'}"
                      style="width: {Math.max(pct, 2)}%"
                    ></div>
                  </div>
                  <div class="mt-1.5 flex items-center justify-between gap-2 text-xs">
                    <span class="text-muted">{pct}% used</span>
                    {#if over}
                      <span class="chip-bad">over by {formatCost(Math.abs(p.remainingEstimate))}</span>
                    {:else}
                      <span class="chip-ok">{formatCost(p.remainingEstimate)} remaining</span>
                    {/if}
                  </div>
                </div>
              {:else}
                <div class="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-[8px] border border-dashed border-line px-3 py-2.5 text-xs">
                  <span class="text-muted">Spent est. <span class="num font-medium text-ink2">{formatCost(p.costEstimate)}</span></span>
                  <span class="text-muted">No credits recorded yet</span>
                </div>
              {/if}

              <!-- Metrics grid -->
              <div class="mt-4 grid grid-cols-2 gap-px overflow-hidden rounded-[8px] border border-line bg-line sm:grid-cols-4">
                <div class="bg-surface px-3 py-2.5">
                  <div class="text-[10px] font-semibold uppercase tracking-[0.1em] text-muted">Tokens</div>
                  <div class="num mt-1 text-[15px] font-semibold">{formatCompact(p.totalTokens)}</div>
                </div>
                <div class="bg-surface px-3 py-2.5">
                  <div class="text-[10px] font-semibold uppercase tracking-[0.1em] text-muted">Cache read</div>
                  <div class="num mt-1 text-[15px] font-semibold">{formatCompact(p.cacheReadTokens)}</div>
                </div>
                <div class="bg-surface px-3 py-2.5">
                  <div class="text-[10px] font-semibold uppercase tracking-[0.1em] text-muted">Hit rate</div>
                  <div class="num mt-1 text-[15px] font-semibold">
                    {p.cacheHitRate > 0 ? (p.cacheHitRate * 100).toFixed(1) + "%" : "—"}
                  </div>
                </div>
                <div class="bg-surface px-3 py-2.5">
                  <div class="text-[10px] font-semibold uppercase tracking-[0.1em] text-muted">Cache saved</div>
                  <div class="num mt-1 text-[15px] font-semibold {p.cacheSavings > 0 ? 'text-ok' : ''}">
                    {p.cacheSavings > 0 ? formatCost(p.cacheSavings) : "—"}
                  </div>
                </div>
              </div>
            </article>
          {/each}
        </div>
      {/if}
    </section>

    <div class="grid gap-5 lg:grid-cols-2">
      <!-- Top models -->
      <section class="card overflow-hidden">
        <div class="flex items-center gap-2 border-b border-line px-6 py-4">
          <Layers size={16} class="text-muted" />
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Top models</h2>
        </div>
        <div class="p-5">
          {#if topModels.length === 0}
            <p class="py-6 text-center text-sm text-muted">No model usage yet.</p>
          {:else}
            <div class="space-y-4">
              {#each topModels as m (m.modelId + m.modelName + m.providerName)}
                <div>
                  <div class="flex items-baseline justify-between gap-3">
                    <div class="min-w-0">
                      <div class="truncate font-mono text-[12px] text-ink2">{m.modelName}</div>
                      <div class="text-[11px] text-muted">{m.providerName} · {formatNumber(m.requests)} req</div>
                    </div>
                    <div class="num shrink-0 text-[13px] font-semibold">{formatCompact(m.totalTokens)}</div>
                  </div>
                  <div class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-surface2">
                    <div class="h-full rounded-full bg-ink/70" style="width: {Math.max(2, Math.round(((m.totalTokens || 0) / maxModelTokens) * 100))}%"></div>
                  </div>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </section>

      <!-- Provider share -->
      <section class="card overflow-hidden">
        <div class="flex items-center gap-2 border-b border-line px-6 py-4">
          <Wallet size={16} class="text-muted" />
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Token share by provider</h2>
        </div>
        <div class="p-5">
          {#if (summary.byProvider ?? []).filter((p) => p.totalTokens > 0).length === 0}
            <p class="py-6 text-center text-sm text-muted">No provider usage yet.</p>
          {:else}
            <div class="space-y-4">
              {#each (summary.byProvider ?? []).filter((p) => p.totalTokens > 0) as p (p.providerId)}
                <div>
                  <div class="flex items-baseline justify-between gap-3">
                    <span class="min-w-0 truncate text-[13px] font-medium">{p.providerName}</span>
                    <span class="num shrink-0 text-[13px] font-semibold">{formatCompact(p.totalTokens)}</span>
                  </div>
                  <div class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-surface2">
                    <div class="h-full rounded-full bg-accent/80" style="width: {Math.max(2, Math.round(((p.totalTokens || 0) / maxProviderTokens) * 100))}%"></div>
                  </div>
                  <div class="mt-1 flex justify-between text-[11px] text-muted">
                    <span>{formatCost(p.costEstimate)} est. spend</span>
                    <span>{formatNumber(Math.round(p.tokensPerDollar))} tokens / $</span>
                  </div>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </section>
    </div>

    <!-- Local API key usage -->
    {#if keyUsage.length > 0}
      <section class="card overflow-hidden">
        <div class="flex items-start justify-between gap-4 border-b border-line px-6 py-5">
          <div class="flex items-start gap-3">
            <div class="flex h-9 w-9 items-center justify-center rounded-[8px] bg-infosoft text-info"><KeyRound size={17} /></div>
            <div>
              <h2 class="text-sm font-semibold tracking-[-0.01em]">Usage by local API key</h2>
              <p class="mt-0.5 text-xs text-muted">Which project/key spent what. Names are kept as a snapshot, so history survives deleting a key.</p>
            </div>
          </div>
        </div>
        <div class="overflow-x-auto">
          <table class="w-full">
            <thead class="border-b border-line bg-surface2/60">
              <tr>
                <th class="th">API key</th><th class="th text-right">Requests</th><th class="th text-right">Input</th>
                <th class="th text-right">Output</th><th class="th text-right">Cache read</th><th class="th text-right">Total tokens</th>
                <th class="th text-right">Cost est.</th>
              </tr>
            </thead>
            <tbody>
              {#each keyUsage as k (k.apiKeyId + k.apiKeyName)}
                <tr class="border-b border-line/70 last:border-0 hover:bg-surface2/40">
                  <td class="td font-medium">{k.apiKeyName || "Unnamed key"}</td>
                  <td class="td num text-right">{formatNumber(k.requests)}</td>
                  <td class="td num text-right">{formatCompact(k.promptTokens)}</td>
                  <td class="td num text-right">{formatCompact(k.completionTokens)}</td>
                  <td class="td num text-right">{formatCompact(k.cacheReadTokens)}</td>
                  <td class="td num text-right font-semibold">{formatCompact(k.totalTokens)}</td>
                  <td class="td num text-right">{formatCost(k.costEstimate)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </section>
    {/if}

    <!-- Recent requests -->
    <section class="card overflow-hidden">
      <div class="flex items-center justify-between border-b border-line px-6 py-4">
        <h2 class="text-sm font-semibold tracking-[-0.01em]">Recent requests</h2>
        <span class="eyebrow">latest 15</span>
      </div>
      <div class="overflow-x-auto">
        <table class="w-full">
          <thead class="border-b border-line bg-surface2/60">
            <tr>
              <th class="th">Time</th><th class="th">Requested</th><th class="th">Routed to</th>
              <th class="th text-right">In</th><th class="th text-right">Out</th><th class="th text-right">Cache</th>
              <th class="th text-right">Cost</th><th class="th">Status</th>
            </tr>
          </thead>
          <tbody>
            {#each (summary.recent ?? []).slice(0, 15) as e (e.id)}
              <tr class="border-b border-line/70 last:border-0 hover:bg-surface2/40">
                <td class="td whitespace-nowrap text-xs text-muted">{formatDate(e.createdAt)}</td>
                <td class="td font-mono text-xs">{e.requestedModel || "auto"}</td>
                <td class="td text-xs">
                  {#if e.modelName}
                    <span class="font-mono">{e.modelName}</span><span class="text-muted"> · {e.providerName}</span>
                  {:else}
                    <span class="text-muted">—</span>
                  {/if}
                </td>
                <td class="td num text-right">{formatNumber(e.promptTokens)}</td>
                <td class="td num text-right">{formatNumber(e.completionTokens)}</td>
                <td class="td num text-right">{formatNumber(e.cacheReadTokens)}</td>
                <td class="td num text-right">{formatCost(e.costEstimate, e.currency)}</td>
                <td class="td">
                  {#if e.status === "success"}
                    <span class="chip-ok">ok</span>
                  {:else}
                    <span class="chip-bad">{e.errorCode || e.status || "error"}</span>
                  {/if}
                </td>
              </tr>
            {/each}
            {#if (summary.recent ?? []).length === 0}
              <tr><td class="td py-10 text-center text-sm text-muted" colspan="8">No requests yet. Point a client at your local endpoint to see usage here.</td></tr>
            {/if}
          </tbody>
        </table>
      </div>
    </section>
  </div>
{:else if loading}
  <div class="card p-10 text-center text-sm text-muted">Loading usage…</div>
{/if}
