<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Provider, Credit } from "../../../bindings/keyroute/internal/store/models";
  import type { ProviderInput } from "../../../bindings/keyroute/internal/providers/models";
  import PageHeader from "../components/PageHeader.svelte";
  import Modal from "../components/Modal.svelte";
  import ProviderWizard from "../components/ProviderWizard.svelte";
  import {
    Plus, RefreshCw, CloudDownload, PlugZap, Wallet, Pencil, Trash2, Power,
    ShieldCheck, ShieldAlert, Coins, X, Check, LoaderCircle, Building2, Tag,
  } from "lucide-svelte";
  import { errorMessage, formatCost, formatDate } from "../format";
  import { toasts } from "../toast.svelte";

  let providers = $state<Provider[]>([]);
  let loading = $state(true);
  let wizardOpen = $state(false);
  let wizardExisting = $state<ProviderInput | null>(null);
  let busyId = $state<number>(0);
  let busyAction = $state("");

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
    wizardExisting = null;
    wizardOpen = true;
  }

  function openEdit(p: Provider) {
    wizardExisting = {
      id: p.id, name: p.name, protocol: p.protocol, baseUrl: p.baseUrl,
      apiKey: "", clearKey: false, account: p.account ?? "", tag: p.tag ?? "",
      manualRetry: p.manualRetry ?? false, enabled: p.enabled, notes: p.notes,
    };
    wizardOpen = true;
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
        apiKey: "", clearKey: false, account: p.account ?? "", tag: p.tag ?? "",
        manualRetry: p.manualRetry ?? false, enabled: !p.enabled, notes: p.notes,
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

  async function onWizardSaved() {
    await load();
  }
</script>

<PageHeader eyebrow="Configure" title="Providers" subtitle="Connect OpenAI-compatible or Anthropic-compatible endpoints. Add multiple accounts of the same provider with account names and tags.">
  {#snippet actions()}
    <button class="btn-accent" onclick={openAdd}><Plus size={16} /> Add provider</button>
  {/snippet}
</PageHeader>

{#if loading}
  <div class="card p-10 text-center text-sm text-muted">Loading providers…</div>
{:else if providers.length === 0}
  <div class="card flex flex-col items-center px-8 py-16 text-center">
    <div class="flex h-12 w-12 items-center justify-center rounded-[10px] bg-accentsoft text-accent"><PlugZap size={22} /></div>
    <h2 class="mt-4 text-base font-semibold">No providers connected</h2>
    <p class="mt-1 max-w-sm text-sm text-muted">Add an upstream provider with its base URL and API key, pick only the models you need, then validate them — all in one guided flow.</p>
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
              {#if p.manualRetry}
                <span class="chip-warn" title="Manual retry only: never falls back to another provider/model">Manual retry</span>
              {/if}
            </div>

            {#if p.account || p.tag}
              <div class="mt-2 flex flex-wrap items-center gap-1.5">
                {#if p.account}<span class="chip-accent"><Building2 size={11} />{p.account}</span>{/if}
                {#if p.tag}<span class="chip-violet"><Tag size={11} />{p.tag}</span>{/if}
              </div>
            {/if}

            <div class="mt-1.5 truncate font-mono text-xs text-muted">{p.baseUrl}</div>
            {#if p.notes}<p class="mt-1.5 text-xs italic text-muted">{p.notes}</p>{/if}

            <div class="mt-4 flex flex-wrap gap-2">
              <div class="rounded-[6px] bg-surface2 px-3 py-1.5">
                <span class="text-[11px] text-muted">Models</span>
                <span class="num ml-1.5 text-[13px] font-semibold">{p.modelCount}</span>
              </div>
              <div class="rounded-[6px] bg-surface2 px-3 py-1.5">
                <span class="text-[11px] text-muted">Credits</span>
                <span class="num ml-1.5 text-[13px] font-semibold">{formatCost(p.creditTotal)}</span>
              </div>
              <div class="rounded-[6px] bg-surface2 px-3 py-1.5">
                <span class="text-[11px] text-muted">Spent</span>
                <span class="num ml-1.5 text-[13px] font-semibold">{formatCost(p.spentEstimate)}</span>
              </div>
              <div class="rounded-[6px] px-3 py-1.5 {p.creditTotal - p.spentEstimate < 0 ? 'bg-badsoft' : 'bg-oksoft'}">
                <span class="text-[11px] text-muted">Remaining</span>
                <span class="num ml-1.5 text-[13px] font-semibold {p.creditTotal - p.spentEstimate < 0 ? 'text-bad' : 'text-ok'}">{formatCost(p.creditTotal - p.spentEstimate)}</span>
              </div>
            </div>
          </div>

          <div class="flex max-w-[420px] flex-wrap items-center justify-end gap-1.5">
            <button class="btn-secondary btn-sm" onclick={() => toggleEnabled(p)}>
              <Power size={14} />{p.enabled ? "Disable" : "Enable"}
            </button>
            <button class="btn-secondary btn-sm" onclick={() => openEdit(p)} title="Edit provider & pick models">
              <CloudDownload size={14} /> Models & settings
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

{#if wizardOpen}
  <ProviderWizard
    initial={wizardExisting}
    onclose={() => (wizardOpen = false)}
    onsaved={onWizardSaved}
  />
{/if}

{#if creditsProvider}
  <Modal
    title={`Credits — ${creditsProvider.name}`}
    subtitle="Record manual top-ups. Spend is estimated from usage and model pricing."
    onclose={() => (creditsProvider = null)}
    wide
  >
    <div class="flex flex-wrap gap-2 rounded-[8px] border border-line bg-surface2/50 p-3">
      <input class="input !w-28 !py-2" type="number" min="0" step="0.01" placeholder="Amount" bind:value={creditAmount} />
      <input class="input !w-20 !py-2 font-mono" placeholder="USD" bind:value={creditCurrency} />
      <input class="input !flex-1 !py-2" placeholder="Note (optional)" bind:value={creditNote} />
      <button class="btn-accent" onclick={addCredit}><Plus size={15} /> Add</button>
    </div>

    <div class="mt-4 max-h-72 overflow-y-auto rounded-[8px] border border-line">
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
