<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Model } from "../../../bindings/keyroute/internal/store/models";
  import { errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let models = $state<Model[]>([]);
  let loading = $state(true);
  let search = $state("");
  let providerFilter = $state("");
  let editing = $state<Model | null>(null);
  let saving = $state(false);

  let providers = $state<string[]>([]);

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

  async function move(index: number, dir: -1 | 1) {
    const target = index + dir;
    if (target < 0 || target >= models.length) return;
    const next = [...models];
    [next[index], next[target]] = [next[target], next[index]];
    models = next;
    try {
      await AppService.ReorderModels(models.map((m) => m.id));
    } catch (e) {
      toasts.error(errorMessage(e));
      await load();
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

<div class="space-y-6">
  <div class="flex items-center justify-between">
    <div>
      <h1 class="text-2xl font-bold tracking-tight">Models & Auto Routing</h1>
      <p class="text-sm text-slate-500 dark:text-slate-400">
        {enabledCount} of {models.length} models enabled. Order defines both display order and the <code class="rounded bg-slate-100 px-1 dark:bg-slate-800">auto</code> fallback priority.
      </p>
    </div>
    <button class="btn-secondary" onclick={load}>Refresh</button>
  </div>

  <div class="card p-4">
    <div class="flex flex-wrap gap-3">
      <input class="input max-w-sm flex-1" placeholder="Search models or providers…" bind:value={search} />
      <select class="input max-w-[200px]" bind:value={providerFilter}>
        <option value="">All providers</option>
        {#each providers as p (p)}
          <option value={p}>{p}</option>
        {/each}
      </select>
    </div>
  </div>

  {#if loading}
    <div class="card p-8 text-center text-sm text-slate-500">Loading models…</div>
  {:else if models.length === 0}
    <div class="card p-10 text-center">
      <div class="text-3xl">⇅</div>
      <h2 class="mt-2 text-base font-semibold">No models yet</h2>
      <p class="mt-1 text-sm text-slate-500 dark:text-slate-400">Add a provider and click "Sync models" to discover its models.</p>
    </div>
  {:else}
    <div class="card overflow-hidden">
      <div class="overflow-x-auto">
        <table class="w-full">
          <thead class="border-b border-slate-200 bg-slate-50 dark:border-slate-800 dark:bg-slate-900/60">
            <tr>
              <th class="th w-24">Priority</th>
              <th class="th">Model</th>
              <th class="th">Provider</th>
              <th class="th">Capabilities</th>
              <th class="th">Limits</th>
              <th class="th w-24">Enabled</th>
              <th class="th w-28"></th>
            </tr>
          </thead>
          <tbody>
            {#each filtered as m, i (m.id)}
              <tr class="border-b border-slate-100 last:border-0 dark:border-slate-800/60">
                <td class="td">
                  <div class="flex items-center gap-1">
                    <button class="rounded p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 disabled:opacity-30 dark:hover:bg-slate-800" onclick={() => move(i, -1)} disabled={i === 0} title="Move up">▲</button>
                    <button class="rounded p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 disabled:opacity-30 dark:hover:bg-slate-800" onclick={() => move(i, 1)} disabled={i === filtered.length - 1} title="Move down">▼</button>
                  </div>
                </td>
                <td class="td">
                  <div class="font-medium">{m.displayName || m.upstreamModelId}</div>
                  <div class="font-mono text-xs text-slate-500 dark:text-slate-400">{m.upstreamModelId}</div>
                </td>
                <td class="td text-sm">{m.providerName}</td>
                <td class="td">
                  <div class="flex flex-wrap gap-1">
                    {#if m.supportsVision}<span class="badge bg-violet-100 text-violet-700 dark:bg-violet-950/60 dark:text-violet-300">vision</span>{/if}
                    {#if m.supportsThinking}<span class="badge bg-sky-100 text-sky-700 dark:bg-sky-950/60 dark:text-sky-300">thinking{m.thinkingLevel ? `:${m.thinkingLevel}` : ""}</span>{/if}
                    {#if m.supportsTools}<span class="badge bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300">tools</span>{/if}
                  </div>
                </td>
                <td class="td text-xs text-slate-500 dark:text-slate-400">
                  {m.contextLimit ? `${(m.contextLimit / 1000).toFixed(0)}k ctx` : "ctx —"}
                  {m.outputLimit ? ` · ${(m.outputLimit / 1000).toFixed(0)}k out` : ""}
                </td>
                <td class="td">
                  <button
                    class="relative inline-flex h-6 w-11 items-center rounded-full transition {m.enabled ? 'bg-indigo-600' : 'bg-slate-300 dark:bg-slate-700'}"
                    onclick={() => toggle(m)}
                    role="switch"
                    aria-checked={m.enabled}
                    aria-label={`Toggle ${m.upstreamModelId}`}
                  >
                    <span class="inline-block h-4 w-4 transform rounded-full bg-white transition {m.enabled ? 'translate-x-6' : 'translate-x-1'}"></span>
                  </button>
                </td>
                <td class="td text-right">
                  <button class="text-xs font-medium text-indigo-600 hover:underline dark:text-indigo-400" onclick={() => openEdit(m)}>Settings</button>
                  <button class="ml-3 text-xs font-medium text-red-600 hover:underline dark:text-red-400" onclick={() => remove(m)}>Delete</button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      {#if filtered.length === 0}
        <p class="py-8 text-center text-sm text-slate-500">No models match your search.</p>
      {/if}
    </div>
  {/if}
</div>

{#if editing}
  <div class="fixed inset-0 z-40 flex items-center justify-center bg-slate-900/40 p-4 backdrop-blur-sm" role="dialog" aria-modal="true">
    <div class="card max-h-[90vh] w-full max-w-xl overflow-y-auto p-6">
      <h2 class="text-lg font-semibold">Model settings</h2>
      <div class="mt-1 font-mono text-xs text-slate-500">{editing.providerName} · {editing.upstreamModelId}</div>

      <div class="mt-4 space-y-4">
        <div>
          <label class="label" for="mdisplay">Display name</label>
          <input id="mdisplay" class="input" bind:value={editing.displayName} />
        </div>

        <fieldset>
          <legend class="label">Capabilities</legend>
          <div class="grid grid-cols-2 gap-2 text-sm">
            <label class="flex items-center gap-2"><input type="checkbox" bind:checked={editing.supportsVision} /> Vision (image input)</label>
            <label class="flex items-center gap-2"><input type="checkbox" bind:checked={editing.supportsThinking} /> Thinking / reasoning</label>
            <label class="flex items-center gap-2"><input type="checkbox" bind:checked={editing.supportsTools} /> Tool calling</label>
            <label class="flex items-center gap-2"><input type="checkbox" bind:checked={editing.enabled} /> Enabled</label>
          </div>
        </fieldset>

        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="label" for="mthink">Default thinking level</label>
            <select id="mthink" class="input" bind:value={editing.thinkingLevel}>
              <option value="">Default / none</option>
              <option value="low">low</option>
              <option value="medium">medium</option>
              <option value="high">high</option>
            </select>
          </div>
          <div>
            <label class="label" for="mcur">Currency</label>
            <input id="mcur" class="input" bind:value={editing.currency} />
          </div>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="label" for="mctx">Context limit (tokens)</label>
            <input id="mctx" class="input" type="number" min="0" bind:value={editing.contextLimit} />
          </div>
          <div>
            <label class="label" for="mout">Output limit (tokens)</label>
            <input id="mout" class="input" type="number" min="0" bind:value={editing.outputLimit} />
          </div>
        </div>

        <fieldset>
          <legend class="label">Pricing (per 1M tokens)</legend>
          <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div>
              <label class="mb-1 block text-xs text-slate-500" for="minp">Input</label>
              <input id="minp" class="input" type="number" min="0" step="0.0001" bind:value={editing.inputPrice} />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-500" for="moutp">Output</label>
              <input id="moutp" class="input" type="number" min="0" step="0.0001" bind:value={editing.outputPrice} />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-500" for="mcr">Cache read</label>
              <input id="mcr" class="input" type="number" min="0" step="0.0001" bind:value={editing.cacheReadPrice} />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-500" for="mcw">Cache write</label>
              <input id="mcw" class="input" type="number" min="0" step="0.0001" bind:value={editing.cacheWritePrice} />
            </div>
          </div>
        </fieldset>

        <div class="text-xs text-slate-500 dark:text-slate-400">Metadata source: {editing.metadataSource}</div>
      </div>

      <div class="mt-5 flex justify-end gap-2">
        <button class="btn-secondary" onclick={() => (editing = null)}>Cancel</button>
        <button class="btn-primary" onclick={saveEdit} disabled={saving}>{saving ? "Saving…" : "Save"}</button>
      </div>
    </div>
  </div>
{/if}
