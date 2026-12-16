<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Provider } from "../../../bindings/keyroute/internal/store/models";
  import type { Credit } from "../../../bindings/keyroute/internal/store/models";
  import type { ProviderInput } from "../../../bindings/keyroute/internal/providers/models";
  import { errorMessage, formatCost, formatDate } from "../format";
  import { toasts } from "../toast.svelte";

  let providers = $state<Provider[]>([]);
  let loading = $state(true);
  let showForm = $state(false);
  let editingId = $state<number>(0);
  let busyId = $state<number>(0);

  let form = $state<ProviderInput>({
    id: 0,
    name: "",
    protocol: "openai",
    baseUrl: "",
    apiKey: "",
    clearKey: false,
    enabled: true,
    notes: "",
  });
  let testing = $state(false);
  let saving = $state(false);

  // Credits panel state
  let creditsProvider = $state<Provider | null>(null);
  let credits = $state<Credit[]>([]);
  let creditAmount = $state<number>(0);
  let creditCurrency = $state("USD");
  let creditNote = $state("");

  async function load() {
    loading = true;
    try {
      providers = (await AppService.ListProviders()) ?? [];
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  function openAdd() {
    editingId = 0;
    form = { id: 0, name: "", protocol: "openai", baseUrl: "", apiKey: "", clearKey: false, enabled: true, notes: "" };
    showForm = true;
  }

  function openEdit(p: Provider) {
    editingId = p.id;
    form = {
      id: p.id,
      name: p.name,
      protocol: p.protocol,
      baseUrl: p.baseUrl,
      apiKey: "",
      clearKey: false,
      enabled: p.enabled,
      notes: p.notes,
    };
    showForm = true;
  }

  async function save() {
    saving = true;
    try {
      if (editingId) {
        await AppService.UpdateProvider({ ...form, id: editingId });
        toasts.success("Provider updated");
      } else {
        await AppService.CreateProvider({ ...form, id: 0 });
        toasts.success("Provider added");
      }
      showForm = false;
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      saving = false;
    }
  }

  async function test() {
    testing = true;
    try {
      await AppService.TestProviderInput(form);
      toasts.success("Connection successful — provider answered with models");
    } catch (e) {
      toasts.error("Connection failed: " + errorMessage(e));
    } finally {
      testing = false;
    }
  }

  async function remove(p: Provider) {
    if (!confirm(`Delete provider "${p.name}" and all its models?`)) return;
    try {
      await AppService.DeleteProvider(p.id);
      toasts.success("Provider deleted");
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function toggleEnabled(p: Provider) {
    try {
      await AppService.UpdateProvider({
        id: p.id, name: p.name, protocol: p.protocol, baseUrl: p.baseUrl,
        apiKey: "", clearKey: false, enabled: !p.enabled, notes: p.notes,
      });
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function testSaved(p: Provider) {
    busyId = p.id;
    try {
      await AppService.TestProvider(p.id);
      toasts.success(`${p.name}: connection OK`);
    } catch (e) {
      toasts.error(`${p.name}: ${errorMessage(e)}`);
    } finally {
      busyId = 0;
    }
  }

  async function syncModels(p: Provider) {
    busyId = p.id;
    try {
      const res = await AppService.SyncProviderModels(p.id);
      toasts.success(`${p.name}: found ${res.discovered} models, added ${res.added} new`);
      await load();
    } catch (e) {
      toasts.error(`${p.name}: ${errorMessage(e)}`);
    } finally {
      busyId = 0;
    }
  }

  async function openCredits(p: Provider) {
    creditsProvider = p;
    try {
      credits = (await AppService.ListCredits(p.id)) ?? [];
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function addCredit() {
    if (!creditsProvider) return;
    if (!creditAmount || creditAmount <= 0) {
      toasts.error("Enter a positive credit amount");
      return;
    }
    try {
      await AppService.AddCredit(creditsProvider.id, creditAmount, creditCurrency, creditNote);
      creditAmount = 0;
      creditNote = "";
      credits = (await AppService.ListCredits(creditsProvider.id)) ?? [];
      await load();
      toasts.success("Credit added");
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function deleteCredit(id: number) {
    if (!creditsProvider) return;
    try {
      await AppService.DeleteCredit(id);
      credits = (await AppService.ListCredits(creditsProvider.id)) ?? [];
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }
</script>

<div class="space-y-6">
  <div class="flex items-center justify-between">
    <div>
      <h1 class="text-2xl font-bold tracking-tight">Providers</h1>
      <p class="text-sm text-slate-500 dark:text-slate-400">Add OpenAI-compatible or Anthropic-compatible endpoints and store keys securely.</p>
    </div>
    <button class="btn-primary" onclick={openAdd}>+ Add provider</button>
  </div>

  {#if loading}
    <div class="card p-8 text-center text-sm text-slate-500">Loading providers…</div>
  {:else if providers.length === 0}
    <div class="card p-10 text-center">
      <div class="text-3xl">⚿</div>
      <h2 class="mt-2 text-base font-semibold">No providers yet</h2>
      <p class="mt-1 text-sm text-slate-500 dark:text-slate-400">Add your first provider to start discovering models.</p>
      <button class="btn-primary mt-4" onclick={openAdd}>+ Add provider</button>
    </div>
  {:else}
    <div class="space-y-3">
      {#each providers as p (p.id)}
        <div class="card p-4">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <h3 class="truncate text-base font-semibold">{p.name}</h3>
                <span class="badge bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300">{p.protocol}</span>
                {#if p.enabled}
                  <span class="badge bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300">Enabled</span>
                {:else}
                  <span class="badge bg-slate-200 text-slate-600 dark:bg-slate-800 dark:text-slate-400">Disabled</span>
                {/if}
                {#if p.hasKey}
                  <span class="badge bg-indigo-100 text-indigo-700 dark:bg-indigo-950/60 dark:text-indigo-300">Key stored</span>
                {:else}
                  <span class="badge bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300">No key</span>
                {/if}
              </div>
              <div class="mt-1 break-all font-mono text-xs text-slate-500 dark:text-slate-400">{p.baseUrl}</div>
              <div class="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
                <span>{p.modelCount} models</span>
                <span>Credits: {formatCost(p.creditTotal)}</span>
                <span>Spent est.: {formatCost(p.spentEstimate)}</span>
                <span>Remaining est.: {formatCost(p.creditTotal - p.spentEstimate)}</span>
              </div>
              {#if p.notes}<p class="mt-1 text-xs italic text-slate-500">{p.notes}</p>{/if}
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <button class="btn-secondary" onclick={() => toggleEnabled(p)}>{p.enabled ? "Disable" : "Enable"}</button>
              <button class="btn-secondary" onclick={() => syncModels(p)} disabled={busyId === p.id}>
                {busyId === p.id ? "Working…" : "Sync models"}
              </button>
              <button class="btn-secondary" onclick={() => testSaved(p)} disabled={busyId === p.id}>Test</button>
              <button class="btn-secondary" onclick={() => openCredits(p)}>Credits</button>
              <button class="btn-secondary" onclick={() => openEdit(p)}>Edit</button>
              <button class="btn-danger" onclick={() => remove(p)}>Delete</button>
            </div>
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>

{#if showForm}
  <div class="fixed inset-0 z-40 flex items-center justify-center bg-slate-900/40 p-4 backdrop-blur-sm" role="dialog" aria-modal="true">
    <div class="card w-full max-w-lg p-6">
      <h2 class="text-lg font-semibold">{editingId ? "Edit provider" : "Add provider"}</h2>
      <p class="mt-1 text-xs text-slate-500">API keys are stored in the OS keychain when available.</p>
      <div class="mt-4 space-y-3">
        <div>
          <label class="label" for="pname">Name</label>
          <input id="pname" class="input" placeholder="DeepSeek, OpenRouter, Anthropic…" bind:value={form.name} />
        </div>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="label" for="pproto">Protocol</label>
            <select id="pproto" class="input" bind:value={form.protocol}>
              <option value="openai">OpenAI-compatible</option>
              <option value="anthropic">Anthropic-compatible</option>
            </select>
          </div>
          <div>
            <label class="label" for="pbase">Base URL</label>
            <input id="pbase" class="input" placeholder="https://api.example.com/v1" bind:value={form.baseUrl} />
          </div>
        </div>
        <div>
          <label class="label" for="pkey">API key {editingId ? "(leave blank to keep current)" : ""}</label>
          <input id="pkey" class="input font-mono" type="password" autocomplete="off" placeholder="sk-..." bind:value={form.apiKey} />
          {#if editingId}
            <label class="mt-2 flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300">
              <input type="checkbox" bind:checked={form.clearKey} /> Remove stored API key
            </label>
          {/if}
        </div>
        <div>
          <label class="label" for="pnotes">Notes (optional)</label>
          <input id="pnotes" class="input" bind:value={form.notes} />
        </div>
        <label class="flex items-center gap-2 text-sm">
          <input type="checkbox" bind:checked={form.enabled} /> Enabled
        </label>
      </div>
      <div class="mt-5 flex items-center justify-between gap-2">
        <button class="btn-secondary" onclick={test} disabled={testing || !form.baseUrl}>{testing ? "Testing…" : "Test connection"}</button>
        <div class="flex gap-2">
          <button class="btn-secondary" onclick={() => (showForm = false)}>Cancel</button>
          <button class="btn-primary" onclick={save} disabled={saving || !form.name || !form.baseUrl}>{saving ? "Saving…" : "Save"}</button>
        </div>
      </div>
    </div>
  </div>
{/if}

{#if creditsProvider}
  <div class="fixed inset-0 z-40 flex items-center justify-center bg-slate-900/40 p-4 backdrop-blur-sm" role="dialog" aria-modal="true">
    <div class="card w-full max-w-lg p-6">
      <div class="flex items-center justify-between">
        <h2 class="text-lg font-semibold">Credits — {creditsProvider.name}</h2>
        <button class="btn-secondary" onclick={() => (creditsProvider = null)}>Close</button>
      </div>
      <p class="mt-1 text-xs text-slate-500">Record manual top-ups. Spend is estimated from usage and model pricing.</p>
      <div class="mt-4 grid grid-cols-[1fr_100px_1fr_auto] gap-2">
        <input class="input" type="number" min="0" step="0.01" placeholder="Amount" bind:value={creditAmount} />
        <input class="input" placeholder="USD" bind:value={creditCurrency} />
        <input class="input" placeholder="Note (optional)" bind:value={creditNote} />
        <button class="btn-primary" onclick={addCredit}>Add</button>
      </div>
      <div class="mt-4 max-h-64 overflow-y-auto">
        {#if credits.length === 0}
          <p class="py-6 text-center text-sm text-slate-500">No credits recorded yet.</p>
        {:else}
          <table class="w-full">
            <thead class="border-b border-slate-200 dark:border-slate-800">
              <tr><th class="th">Date</th><th class="th">Amount</th><th class="th">Note</th><th class="th"></th></tr>
            </thead>
            <tbody>
              {#each credits as c (c.id)}
                <tr class="border-b border-slate-100 dark:border-slate-800/60">
                  <td class="td text-xs">{formatDate(c.createdAt)}</td>
                  <td class="td font-medium">{formatCost(c.amount, c.currency)}</td>
                  <td class="td text-xs">{c.note || "—"}</td>
                  <td class="td text-right"><button class="text-xs text-red-600 hover:underline dark:text-red-400" onclick={() => deleteCredit(c.id)}>Delete</button></td>
                </tr>
              {/each}
            </tbody>
          </table>
        {/if}
      </div>
    </div>
  </div>
{/if}
