<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Provider, Credit } from "../../../bindings/keyroute/internal/store/models";
  import type { ProviderInput } from "../../../bindings/keyroute/internal/providers/models";
  import PageHeader from "../components/PageHeader.svelte";
  import Modal from "../components/Modal.svelte";
  import {
    Plus, RefreshCw, CloudDownload, PlugZap, Wallet, Pencil, Trash2, Power,
    ShieldCheck, ShieldAlert, Coins, X, Check, LoaderCircle,
  } from "lucide-svelte";
  import { errorMessage, formatCost, formatDate } from "../format";
  import { toasts } from "../toast.svelte";

  let providers = $state<Provider[]>([]);
  let loading = $state(true);
  let showForm = $state(false);
  let editingId = $state<number>(0);
  let busyId = $state<number>(0);
  let busyAction = $state("");

  let form = $state<ProviderInput>({
    id: 0, name: "", protocol: "openai", baseUrl: "", apiKey: "", clearKey: false, enabled: true, notes: "",
  });
  let testing = $state(false);
  let saving = $state(false);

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
    form = { id: p.id, name: p.name, protocol: p.protocol, baseUrl: p.baseUrl, apiKey: "", clearKey: false, enabled: p.enabled, notes: p.notes };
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
    busyId = p.id; busyAction = "test";
    try {
      await AppService.TestProvider(p.id);
      toasts.success(`${p.name}: connection OK`);
    } catch (e) {
      toasts.error(`${p.name}: ${errorMessage(e)}`);
    } finally {
      busyId = 0; busyAction = "";
    }
  }

  async function syncModels(p: Provider) {
    busyId = p.id; busyAction = "sync";
    try {
      const res = await AppService.SyncProviderModels(p.id);
      toasts.success(`${p.name}: found ${res.discovered} models, ${res.added} new`);
      await load();
    } catch (e) {
      toasts.error(`${p.name}: ${errorMessage(e)}`);
    } finally {
      busyId = 0; busyAction = "";
    }
  }

  async function openCredits(p: Provider) {
    creditsProvider = p;
    creditAmount = 0; creditNote = ""; creditCurrency = "USD";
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
      creditAmount = 0; creditNote = "";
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

  function isBusy(p: Provider, action: string) {
    return busyId === p.id && busyAction === action;
  }
</script>

<PageHeader eyebrow="Configure" title="Providers" subtitle="Connect OpenAI-compatible or Anthropic-compatible endpoints. API keys are stored in your OS keychain when available.">
  {#snippet actions()}
    <button class="btn-accent" onclick={openAdd}><Plus size={16} /> Add provider</button>
  {/snippet}
</PageHeader>

{#if loading}
  <div class="card p-10 text-center text-sm text-muted">Loading providers…</div>
{:else if providers.length === 0}
  <div class="card flex flex-col items-center px-8 py-16 text-center">
    <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-accentsoft text-accent"><PlugZap size={22} /></div>
    <h2 class="mt-4 text-base font-semibold">No providers connected</h2>
    <p class="mt-1 max-w-sm text-sm text-muted">Add an upstream provider with its base URL and API key, then sync its models to start routing requests.</p>
    <button class="btn-accent mt-5" onclick={openAdd}><Plus size={16} /> Add your first provider</button>
  </div>
{:else}
  <div class="space-y-4">
    {#each providers as p (p.id)}
      <article class="card p-5 transition hover:border-linestrong">
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="truncate text-[15px] font-semibold tracking-[-0.01em]">{p.name}</h3>
              <span class="chip-neutral font-mono">{p.protocol === "anthropic" ? "Anthropic" : "OpenAI"}</span>
              {#if p.enabled}
                <span class="chip-ok"><span class="h-1.5 w-1.5 rounded-full bg-ok"></span>Enabled</span>
              {:else}
                <span class="chip-neutral">Disabled</span>
              {/if}
              {#if p.hasKey}
                <span class="chip-info"><ShieldCheck size={11} />Key stored</span>
              {:else}
                <span class="chip-warn"><ShieldAlert size={11} />No key</span>
              {/if}
            </div>
            <div class="mt-1.5 truncate font-mono text-xs text-muted">{p.baseUrl}</div>
            {#if p.notes}<p class="mt-1.5 text-xs italic text-muted">{p.notes}</p>{/if}

            <div class="mt-4 flex flex-wrap gap-2">
              <div class="rounded-lg bg-surface2 px-3 py-1.5">
                <span class="text-[11px] text-muted">Models</span>
                <span class="num ml-1.5 text-[13px] font-semibold">{p.modelCount}</span>
              </div>
              <div class="rounded-lg bg-surface2 px-3 py-1.5">
                <span class="text-[11px] text-muted">Credits</span>
                <span class="num ml-1.5 text-[13px] font-semibold">{formatCost(p.creditTotal)}</span>
              </div>
              <div class="rounded-lg bg-surface2 px-3 py-1.5">
                <span class="text-[11px] text-muted">Spent</span>
                <span class="num ml-1.5 text-[13px] font-semibold">{formatCost(p.spentEstimate)}</span>
              </div>
              <div class="rounded-lg px-3 py-1.5 {p.creditTotal - p.spentEstimate < 0 ? 'bg-badsoft' : 'bg-oksoft'}">
                <span class="text-[11px] text-muted">Remaining</span>
                <span class="num ml-1.5 text-[13px] font-semibold {p.creditTotal - p.spentEstimate < 0 ? 'text-bad' : 'text-ok'}">{formatCost(p.creditTotal - p.spentEstimate)}</span>
              </div>
            </div>
          </div>

          <div class="flex max-w-[360px] flex-wrap items-center justify-end gap-1.5">
            <button class="btn-secondary btn-sm" onclick={() => toggleEnabled(p)}>
              <Power size={14} />{p.enabled ? "Disable" : "Enable"}
            </button>
            <button class="btn-secondary btn-sm" onclick={() => syncModels(p)} disabled={busyId === p.id}>
              {#if isBusy(p, "sync")}<LoaderCircle size={14} class="animate-spin" />{:else}<CloudDownload size={14} />{/if}
              Sync models
            </button>
            <button class="btn-secondary btn-sm" onclick={() => testSaved(p)} disabled={busyId === p.id}>
              {#if isBusy(p, "test")}<LoaderCircle size={14} class="animate-spin" />{:else}<PlugZap size={14} />{/if}
              Test
            </button>
            <button class="btn-secondary btn-sm" onclick={() => openCredits(p)}><Wallet size={14} />Credits</button>
            <button class="btn-secondary btn-sm" onclick={() => openEdit(p)}><Pencil size={14} />Edit</button>
            <button class="btn-danger" onclick={() => remove(p)}><Trash2 size={14} />Delete</button>
          </div>
        </div>
      </article>
    {/each}
  </div>
{/if}

{#if showForm}
  <Modal
    title={editingId ? "Edit provider" : "Add provider"}
    subtitle={editingId ? "Leave the API key blank to keep the current stored key." : "API keys go to the OS keychain when available, otherwise a local fallback file."}
    onclose={() => (showForm = false)}
  >
    <div class="space-y-4">
      <div>
        <label class="label" for="pname">Display name</label>
        <input id="pname" class="input" placeholder="DeepSeek, OpenRouter, Anthropic…" bind:value={form.name} />
      </div>
      <div class="grid grid-cols-5 gap-3">
        <div class="col-span-2">
          <label class="label" for="pproto">Protocol</label>
          <select id="pproto" class="input" bind:value={form.protocol}>
            <option value="openai">OpenAI-compatible</option>
            <option value="anthropic">Anthropic-compatible</option>
          </select>
        </div>
        <div class="col-span-3">
          <label class="label" for="pbase">Base URL</label>
          <input id="pbase" class="input font-mono !text-[13px]" placeholder="https://api.example.com/v1" bind:value={form.baseUrl} />
        </div>
      </div>
      <div>
        <label class="label" for="pkey">API key</label>
        <input id="pkey" class="input font-mono !text-[13px]" type="password" autocomplete="off" placeholder="sk-…" bind:value={form.apiKey} />
        {#if editingId}
          <label class="mt-2.5 inline-flex cursor-pointer items-center gap-2 text-xs text-muted">
            <input type="checkbox" class="accent-accent" bind:checked={form.clearKey} /> Remove stored API key
          </label>
        {/if}
      </div>
      <div>
        <label class="label" for="pnotes">Notes <span class="normal-case tracking-normal">(optional)</span></label>
        <input id="pnotes" class="input" placeholder="e.g. personal account, tags…" bind:value={form.notes} />
      </div>
      <label class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-line bg-surface2/50 px-3.5 py-3 text-sm">
        <input type="checkbox" class="accent-accent" bind:checked={form.enabled} />
        <span class="font-medium">Enabled</span>
        <span class="text-xs text-muted">— disabled providers are skipped by the auto router</span>
      </label>
    </div>

    {#snippet footer()}
      <button class="btn-secondary" onclick={test} disabled={testing || !form.baseUrl}>
        {#if testing}<LoaderCircle size={15} class="animate-spin" />{:else}<PlugZap size={15} />{/if}
        {testing ? "Testing…" : "Test connection"}
      </button>
      <div class="flex gap-2">
        <button class="btn-secondary" onclick={() => (showForm = false)}>Cancel</button>
        <button class="btn-primary" onclick={save} disabled={saving || !form.name || !form.baseUrl}>
          {saving ? "Saving…" : editingId ? "Save changes" : "Add provider"}
        </button>
      </div>
    {/snippet}
  </Modal>
{/if}

{#if creditsProvider}
  <Modal
    title={`Credits — ${creditsProvider.name}`}
    subtitle="Record manual top-ups. Spend is estimated from usage and model pricing."
    onclose={() => (creditsProvider = null)}
    wide
  >
    <div class="flex flex-wrap gap-2 rounded-xl border border-line bg-surface2/50 p-3">
      <input class="input !w-28 !py-2" type="number" min="0" step="0.01" placeholder="Amount" bind:value={creditAmount} />
      <input class="input !w-20 !py-2 font-mono" placeholder="USD" bind:value={creditCurrency} />
      <input class="input !flex-1 !py-2" placeholder="Note (optional)" bind:value={creditNote} />
      <button class="btn-accent" onclick={addCredit}><Plus size={15} /> Add</button>
    </div>

    <div class="mt-4 max-h-72 overflow-y-auto rounded-xl border border-line">
      {#if credits.length === 0}
        <div class="flex flex-col items-center gap-2 py-10 text-center text-sm text-muted">
          <Coins size={20} class="text-muted/70" />
          No credits recorded yet.
        </div>
      {:else}
        <table class="w-full">
          <thead class="sticky top-0 border-b border-line bg-surface2">
            <tr><th class="th">Date</th><th class="th">Amount</th><th class="th">Note</th><th class="th w-10"></th></tr>
          </thead>
          <tbody>
            {#each credits as c (c.id)}
              <tr class="border-b border-line last:border-0">
                <td class="td text-xs text-muted">{formatDate(c.createdAt)}</td>
                <td class="td num font-semibold">{formatCost(c.amount, c.currency)}</td>
                <td class="td text-xs text-muted">{c.note || "—"}</td>
                <td class="td text-right">
                  <button class="btn-danger !h-7 !w-7 !px-0" onclick={() => deleteCredit(c.id)} aria-label="Delete credit"><X size={13} /></button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </div>

    {#snippet footer()}
      <span class="text-xs text-muted">Spend is re-estimated from all recorded requests.</span>
      <button class="btn-primary" onclick={() => (creditsProvider = null)}><Check size={15} /> Done</button>
    {/snippet}
  </Modal>
{/if}
