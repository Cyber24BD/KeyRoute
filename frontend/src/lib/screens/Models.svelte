<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Model } from "../../../bindings/keyroute/internal/store/models";
  import PageHeader from "../components/PageHeader.svelte";
  import Modal from "../components/Modal.svelte";
  import {
    RefreshCw, Search, Eye, Brain, Wrench, Settings2, Trash2, Route, Check,
    Layers, Sparkles, CornerDownLeft,
  } from "lucide-svelte";
  import { errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let models = $state<Model[]>([]);
  let loading = $state(true);
  let search = $state("");
  let providerFilter = $state("");
  let editing = $state<Model | null>(null);
  let saving = $state(false);
  let providers = $state<string[]>([]);
  let posEditingId = $state<number | null>(null);
  let posInput = $state("");
  let moving = $state(false);

  function focusSelect(node: HTMLInputElement) {
    node.focus();
    node.select();
  }

  function beginPos(m: Model) {
    const index = models.findIndex((x) => x.id === m.id);
    posEditingId = m.id;
    posInput = String(index + 1);
  }

  function cancelPos() {
    posEditingId = null;
    posInput = "";
  }

  async function commitPos(m: Model) {
    const target = Number.parseInt(posInput, 10);
    const current = models.findIndex((x) => x.id === m.id) + 1;
    if (!Number.isFinite(target) || target < 1 || target > models.length || target === current) {
      cancelPos();
      return;
    }
    moving = true;
    try {
      await AppService.MoveModel(m.id, target);
      cancelPos();
      await load();
      toasts.success(`Moved to position ${target}`);
    } catch (e) {
      toasts.error(errorMessage(e));
      cancelPos();
    } finally {
      moving = false;
    }
  }

  async function load() {
    loading = true;
    try {
      models = (await AppService.ListModels()) ?? [];
      providers = [...new Set(models.map((m) => m.providerName))].sort();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  let filtered = $derived(
    models.filter((m) => {
      const q = search.trim().toLowerCase();
      const matchQ = !q || m.upstreamModelId.toLowerCase().includes(q) || m.displayName.toLowerCase().includes(q) || m.providerName.toLowerCase().includes(q);
      const matchP = !providerFilter || m.providerName === providerFilter;
      return matchQ && matchP;
    })
  );

  let enabledCount = $derived(models.filter((m) => m.enabled).length);

  async function toggle(m: Model) {
    try {
      await AppService.UpdateModel({ ...m, enabled: !m.enabled });
      m.enabled = !m.enabled;
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  function openEdit(m: Model) {
    editing = { ...m };
  }

  async function saveEdit() {
    if (!editing) return;
    saving = true;
    try {
      const saved = await AppService.UpdateModel(editing);
      editing = null;
      await load();
      toasts.success(`Saved ${saved.upstreamModelId}`);
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      saving = false;
    }
  }

  async function remove(m: Model) {
    if (!confirm(`Delete model "${m.upstreamModelId}" from the list? You can re-sync it from the provider later.`)) return;
    try {
      await AppService.DeleteModel(m.id);
      await load();
      toasts.success("Model removed");
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }
</script>

<PageHeader
  eyebrow="Configure"
  title="Models & Auto Routing"
  subtitle={`${enabledCount} of ${models.length} models enabled. The order below is both the display order and the fallback priority for the virtual "auto" model.`}
>
  {#snippet actions()}
    <span class="chip-accent hidden sm:inline-flex"><Route size={12} /> model: auto</span>
    <button class="btn-secondary" onclick={load}><RefreshCw size={15} class={loading ? "animate-spin" : ""} /> Refresh</button>
  {/snippet}
</PageHeader>

<div class="card mb-4 flex flex-wrap items-center gap-3 p-3">
  <div class="relative min-w-[200px] flex-1">
    <Search size={15} class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted" />
    <input class="input !py-2 !pl-9" placeholder="Search models or providers…" bind:value={search} />
  </div>
  <select class="input !w-48 !py-2" bind:value={providerFilter} aria-label="Filter by provider">
    <option value="">All providers</option>
    {#each providers as p (p)}
      <option value={p}>{p}</option>
    {/each}
  </select>
</div>

{#if loading}
  <div class="card p-10 text-center text-sm text-muted">Loading models…</div>
{:else if models.length === 0}
  <div class="card flex flex-col items-center px-8 py-16 text-center">
    <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-infosoft text-info"><Layers size={22} /></div>
    <h2 class="mt-4 text-base font-semibold">No models discovered yet</h2>
    <p class="mt-1 max-w-sm text-sm text-muted">Add a provider, then click "Sync models" on its card to discover available models and auto-detect their capabilities.</p>
  </div>
{:else}
  <div class="card overflow-hidden">
    <div class="overflow-x-auto">
      <table class="w-full">
        <thead class="border-b border-line bg-surface2/60">
          <tr>
            <th class="th w-28">Position</th>
            <th class="th">Model</th>
            <th class="th">Provider</th>
            <th class="th">Capabilities</th>
            <th class="th">Limits</th>
            <th class="th w-24 text-center">Active</th>
            <th class="th w-20"></th>
          </tr>
        </thead>
        <tbody>
          {#each filtered as m, i (m.id)}
            {@const realIndex = models.findIndex((x) => x.id === m.id)}
            <tr class="group border-b border-line/70 transition last:border-0 hover:bg-surface2/40 {m.enabled ? '' : 'opacity-55'}">
              <td class="td">
                {#if posEditingId === m.id}
                  <div class="flex items-center gap-1">
                    <input
                      class="input num !h-8 !w-16 !px-2 !py-1 text-center text-xs"
                      type="number"
                      min="1"
                      max={models.length}
                      bind:value={posInput}
                      use:focusSelect
                      disabled={moving}
                      onkeydown={(e) => {
                        if (e.key === "Enter") { e.preventDefault(); commitPos(m); }
                        if (e.key === "Escape") { e.preventDefault(); cancelPos(); }
                      }}
                      onblur={() => { if (!moving) commitPos(m); }}
                      aria-label={`New position for ${m.upstreamModelId}`}
                    />
                    <span class="text-[11px] text-muted">/ {models.length}</span>
                  </div>
                {:else}
                  <button
                    class="group/pos inline-flex items-center gap-1.5 rounded-[6px] border border-transparent px-2 py-1 transition hover:border-line hover:bg-surface2"
                    onclick={() => beginPos(m)}
                    title="Click to type a new position"
                    aria-label={`Position ${realIndex + 1}, click to move`}
                  >
                    <span class="num tabular-nums inline-flex h-6 min-w-6 items-center justify-center rounded-[5px] bg-surface2 px-1.5 text-xs font-semibold text-ink2 group-hover/pos:bg-surface">{realIndex + 1}</span>
                    <CornerDownLeft size={12} class="text-muted opacity-0 transition group-hover/pos:opacity-100" />
                  </button>
                {/if}
              </td>
              <td class="td">
                <div class="font-medium">{m.displayName || m.upstreamModelId}</div>
                <div class="mt-0.5 flex items-center gap-1.5">
                  <span class="font-mono text-[11px] text-muted">{m.upstreamModelId}</span>
                </div>
              </td>
              <td class="td text-muted">{m.providerName}</td>
              <td class="td">
                <div class="flex flex-wrap gap-1">
                  {#if m.supportsVision}<span class="chip-violet"><Eye size={11} />vision</span>{/if}
                  {#if m.supportsThinking}<span class="chip-info"><Brain size={11} />thinking{m.thinkingLevel ? `:${m.thinkingLevel}` : ""}</span>{/if}
                  {#if m.supportsTools}<span class="chip-ok"><Wrench size={11} />tools</span>{/if}
                  {#if m.manualRetry}<span class="chip-warn" title="Manual retry only: no cross-model fallback">manual</span>{/if}
                </div>
              </td>
              <td class="td">
                <div class="flex flex-col gap-0.5 text-[12px] text-muted">
                  <span>{m.contextLimit ? `${(m.contextLimit / 1000).toFixed(0)}k context` : "context —"}</span>
                  <span>{m.outputLimit ? `${(m.outputLimit / 1000).toFixed(0)}k output` : "output —"}</span>
                </div>
              </td>
              <td class="td text-center">
                <button
                  class="relative inline-flex h-5.5 w-10 items-center rounded-full transition {m.enabled ? 'bg-accent' : 'bg-linestrong'}"
                  style="height: 1.375rem; width: 2.5rem"
                  onclick={() => toggle(m)}
                  role="switch"
                  aria-checked={m.enabled}
                  aria-label={`Toggle ${m.upstreamModelId}`}
                >
                  <span class="inline-block h-4 w-4 rounded-full bg-surface shadow-sm transition {m.enabled ? 'translate-x-[1.15rem]' : 'translate-x-[0.2rem]'}"></span>
                </button>
              </td>
              <td class="td">
                <div class="flex items-center justify-end gap-0.5 opacity-0 transition group-hover:opacity-100">
                  <button class="btn-ghost !h-7 !w-7 !px-0" onclick={() => openEdit(m)} title="Model settings" aria-label="Model settings">
                    <Settings2 size={15} />
                  </button>
                  <button class="btn-danger !h-7 !w-7 !px-0" onclick={() => remove(m)} title="Delete model" aria-label="Delete model">
                    <Trash2 size={15} />
                  </button>
                </div>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if filtered.length === 0}
      <p class="py-10 text-center text-sm text-muted">No models match your search.</p>
    {/if}
  </div>
{/if}

{#if editing}
  <Modal
    title="Model settings"
    subtitle={`${editing.providerName} · ${editing.upstreamModelId}`}
    onclose={() => (editing = null)}
    wide
  >
    <div class="space-y-5">
      <div>
        <label class="label" for="mdisplay">Display name</label>
        <input id="mdisplay" class="input" bind:value={editing.displayName} />
      </div>

      <fieldset>
        <legend class="label">Capabilities</legend>
        <div class="grid grid-cols-2 gap-2">
          <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-line px-3.5 py-2.5 text-[13px] transition has-[:checked]:border-violet/40 has-[:checked]:bg-violetsoft/60">
            <input type="checkbox" class="accent-violet" bind:checked={editing.supportsVision} />
            <Eye size={15} class="text-muted" /> <span class="font-medium">Vision</span>
            <span class="text-xs text-muted">image input</span>
          </label>
          <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-line px-3.5 py-2.5 text-[13px] transition has-[:checked]:border-info/40 has-[:checked]:bg-infosoft/60">
            <input type="checkbox" class="accent-blue-600" bind:checked={editing.supportsThinking} />
            <Brain size={15} class="text-muted" /> <span class="font-medium">Thinking</span>
            <span class="text-xs text-muted">reasoning</span>
          </label>
          <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-line px-3.5 py-2.5 text-[13px] transition has-[:checked]:border-ok/40 has-[:checked]:bg-oksoft/60">
            <input type="checkbox" class="accent-emerald-600" bind:checked={editing.supportsTools} />
            <Wrench size={15} class="text-muted" /> <span class="font-medium">Tools</span>
            <span class="text-xs text-muted">function calling</span>
          </label>
          <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-line px-3.5 py-2.5 text-[13px] transition has-[:checked]:border-accent/40 has-[:checked]:bg-accentsoft/60">
            <input type="checkbox" class="accent-accent" bind:checked={editing.enabled} />
            <Check size={15} class="text-muted" /> <span class="font-medium">Enabled</span>
            <span class="text-xs text-muted">in auto routing</span>
          </label>
          <label class="col-span-2 flex cursor-pointer items-center gap-2.5 rounded-xl border border-line px-3.5 py-2.5 text-[13px] transition has-[:checked]:border-warn/40 has-[:checked]:bg-warnsoft/60">
            <input type="checkbox" class="accent-amber-600" bind:checked={editing.manualRetry} />
            <Route size={15} class="text-muted" /> <span class="font-medium">Manual retry only</span>
            <span class="text-xs text-muted">— retry this model with waits; never fall back to the next model</span>
          </label>
        </div>
      </fieldset>

      <div class="grid grid-cols-3 gap-3">
        <div>
          <label class="label" for="mthink">Thinking level</label>
          <select id="mthink" class="input" bind:value={editing.thinkingLevel}>
            <option value="">Default</option>
            <option value="low">low</option>
            <option value="medium">medium</option>
            <option value="high">high</option>
          </select>
        </div>
        <div>
          <label class="label" for="mctx">Context limit</label>
          <input id="mctx" class="input num" type="number" min="0" bind:value={editing.contextLimit} />
        </div>
        <div>
          <label class="label" for="mout">Output limit</label>
          <input id="mout" class="input num" type="number" min="0" bind:value={editing.outputLimit} />
        </div>
      </div>

      <fieldset>
        <legend class="label">Pricing per 1M tokens</legend>
        <div class="grid grid-cols-2 gap-3 sm:grid-cols-5">
          <div>
            <label class="mb-1 block text-xs text-muted" for="minp">Input</label>
            <input id="minp" class="input num" type="number" min="0" step="0.0001" bind:value={editing.inputPrice} />
          </div>
          <div>
            <label class="mb-1 block text-xs text-muted" for="moutp">Output</label>
            <input id="moutp" class="input num" type="number" min="0" step="0.0001" bind:value={editing.outputPrice} />
          </div>
          <div>
            <label class="mb-1 block text-xs text-muted" for="mcr">Cache read</label>
            <input id="mcr" class="input num" type="number" min="0" step="0.0001" bind:value={editing.cacheReadPrice} />
          </div>
          <div>
            <label class="mb-1 block text-xs text-muted" for="mcw">Cache write</label>
            <input id="mcw" class="input num" type="number" min="0" step="0.0001" bind:value={editing.cacheWritePrice} />
          </div>
          <div>
            <label class="mb-1 block text-xs text-muted" for="mcur">Currency</label>
            <input id="mcur" class="input font-mono" bind:value={editing.currency} />
          </div>
        </div>
      </fieldset>

      <div class="flex items-center gap-1.5 text-xs text-muted">
        <Sparkles size={13} />
        Metadata source: <span class="font-medium text-ink2">{editing.metadataSource}</span>
        <span class="text-muted/70">— detected values are defaults; your edits always win.</span>
      </div>
    </div>

    {#snippet footer()}
      <span class="text-xs text-muted">Changes apply to new requests immediately.</span>
      <div class="flex gap-2">
        <button class="btn-secondary" onclick={() => (editing = null)}>Cancel</button>
        <button class="btn-primary" onclick={saveEdit} disabled={saving}>{saving ? "Saving…" : "Save settings"}</button>
      </div>
    {/snippet}
  </Modal>
{/if}
