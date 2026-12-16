<script lang="ts">
  import { onMount, untrack } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { ProviderInput } from "../../../bindings/keyroute/internal/providers/models";
  import type { ModelOption } from "../../../bindings/keyroute/internal/providers/models";
  import type { ValidateResult } from "../../../bindings/keyroute/internal/providers/models";
  import {
    Check, X, Search, PlugZap, ShieldCheck, ShieldAlert, LoaderCircle, ArrowLeft, ArrowRight,
    Sparkles, Eye, Brain, Wrench, CircleCheck, CircleX, CircleDot, ListFilter, Building2, Tag,
  } from "lucide-svelte";
  import { errorMessage, formatCost } from "../format";
  import { toasts } from "../toast.svelte";

  let {
    initial = null,
    onclose,
    onsaved,
  }: {
    initial?: ProviderInput | null;
    onclose: () => void;
    onsaved: () => void;
  } = $props();

  type Step = 1 | 2 | 3;
  const seed = untrack(() => initial);
  let step = $state<Step>(1);
  let editing = $state(seed !== null && seed.id > 0);

  let form = $state<ProviderInput>(
    seed ?? {
      id: 0, name: "", protocol: "openai", baseUrl: "", apiKey: "", clearKey: false,
      account: "", tag: "", manualRetry: false, enabled: true, notes: "",
    }
  );
  let providerId = $state<number>(seed?.id ?? 0);

  // Step 1 state
  let testing = $state(false);
  let saving = $state(false);
  let testOk = $state<boolean | null>(null);
  let testError = $state("");

  // Step 2 state
  let options = $state<ModelOption[]>([]);
  let loadingOptions = $state(false);
  let optionsError = $state("");
  let search = $state("");
  let filter = $state<"all" | "vision" | "tools" | "thinking" | "free">("all");
  let hideAdded = $state(true);
  let selected = $state<Record<string, boolean>>({});
  let importing = $state(false);

  // Step 3 state
  let importedIds = $state<string[]>([]);
  let validating = $state<Record<string, boolean>>({});
  let results = $state<Record<string, ValidateResult>>({});
  let validatingAll = $state(false);

  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Escape" && !testing && !saving && !importing) onclose();
  }

  let filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return options.filter((m) => {
      if (hideAdded && m.alreadyAdded && !selected[m.id]) return false;
      if (filter === "vision" && !m.vision) return false;
      if (filter === "thinking" && !m.thinking) return false;
      if (filter === "tools" && !m.tools) return false;
      if (filter === "free" && (m.inputPrice > 0 || m.outputPrice > 0)) return false;
      if (!q) return true;
      return m.id.toLowerCase().includes(q) || m.displayName.toLowerCase().includes(q);
    });
  });

  let selectedVisibleCount = $derived(filtered.filter((m) => selected[m.id]).length);
  let selectedTotal = $derived(Object.values(selected).filter(Boolean).length);

  async function testConnection() {
    testing = true;
    testOk = null;
    testError = "";
    try {
      await AppService.TestProviderInput(form);
      testOk = true;
    } catch (e) {
      testOk = false;
      testError = errorMessage(e);
    } finally {
      testing = false;
    }
  }

  async function saveAndContinue() {
    saving = true;
    try {
      if (editing && providerId > 0) {
        const p = await AppService.UpdateProvider({ ...form, id: providerId });
        providerId = p.id;
      } else {
        const p = await AppService.CreateProvider({ ...form, id: 0 });
        providerId = p.id;
        editing = true;
      }
      toasts.success("Provider saved");
      step = 2;
      await loadOptions();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      saving = false;
    }
  }

  async function loadOptions() {
    loadingOptions = true;
    optionsError = "";
    try {
      const list = providerId > 0
        ? await AppService.PreviewProviderModels(providerId)
        : await AppService.PreviewModels(form);
      options = list ?? [];
    } catch (e) {
      optionsError = errorMessage(e);
      options = [];
    } finally {
      loadingOptions = false;
    }
  }

  function toggle(id: string) {
    selected = { ...selected, [id]: !selected[id] };
  }

  function selectVisible() {
    const next = { ...selected };
    for (const m of filtered) {
      if (!m.alreadyAdded) next[m.id] = true;
    }
    selected = next;
  }

  function clearSelection() {
    selected = {};
  }

  async function importAndContinue() {
    const ids = Object.entries(selected).filter(([, v]) => v).map(([k]) => k);
    if (ids.length === 0) {
      // Nothing selected: allow skipping straight to finish.
      step = 3;
      return;
    }
    importing = true;
    try {
      await AppService.ImportModels(providerId, ids, true);
      importedIds = ids;
      toasts.success(`Imported ${ids.length} model${ids.length === 1 ? "" : "s"}`);
      step = 3;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      importing = false;
    }
  }

  async function validate(id: string) {
    validating = { ...validating, [id]: true };
    try {
      const res = await AppService.ValidateModel(providerId, id);
      results = { ...results, [id]: res };
    } catch (e) {
      results = { ...results, [id]: { ok: false, message: errorMessage(e), latencyMs: 0 } };
    } finally {
      validating = { ...validating, [id]: false };
    }
  }

  async function validateAll() {
    validatingAll = true;
    for (const id of importedIds) {
      if (!results[id]?.ok && !validating[id]) {
        await validate(id);
      }
    }
    validatingAll = false;
  }

  function finish() {
    onsaved();
    onclose();
  }

  onMount(() => {
    if (providerId > 0) {
      step = 2;
      loadOptions();
    }
  });

  const steps = [
    { n: 1, label: "Provider" },
    { n: 2, label: "Pick models" },
    { n: 3, label: "Validate" },
  ] as const;
</script>

<svelte:window {onkeydown} />

<div class="modal-backdrop">
  <button class="absolute inset-0 h-full w-full cursor-default" tabindex="-1" aria-label="Close dialog" onclick={() => !testing && !saving && !importing && onclose()}></button>
  <div class="modal-panel relative flex max-h-[92vh] w-full max-w-3xl flex-col overflow-hidden !p-0" role="dialog" aria-modal="true" aria-label="Provider setup wizard">
    <!-- Header + steps -->
    <div class="flex items-center justify-between gap-4 border-b border-line px-6 py-4">
      <div class="min-w-0">
        <div class="eyebrow">{editing ? "Edit provider" : "Add provider"}</div>
        <h2 class="mt-0.5 truncate text-[17px] font-semibold tracking-[-0.01em]">
          {form.name || "New provider"}
        </h2>
      </div>
      <div class="flex items-center gap-1.5">
        {#each steps as s, i (s.n)}
          <div class="flex items-center gap-1.5">
            <div class="flex items-center gap-1.5 rounded-[6px] px-2 py-1 {step === s.n ? 'bg-accentsoft text-accent' : step > s.n ? 'text-ok' : 'text-muted'}">
              <span class="flex h-4.5 w-4.5 items-center justify-center rounded-full border text-[10px] font-semibold {step === s.n ? 'border-accent/50 text-accent' : step > s.n ? 'border-ok/40 text-ok' : 'border-line'}">
                {#if step > s.n}<Check size={11} />{:else}{s.n}{/if}
              </span>
              <span class="text-xs font-medium">{s.label}</span>
            </div>
            {#if i < steps.length - 1}<span class="h-px w-4 bg-line"></span>{/if}
          </div>
        {/each}
        <button class="btn-ghost ml-1 !h-8 !w-8 !px-0" onclick={finish} aria-label="Close wizard" disabled={testing || saving || importing}>
          <X size={17} />
        </button>
      </div>
    </div>

    <!-- Body -->
    <div class="min-h-0 flex-1 overflow-y-auto px-6 py-5">
      {#if step === 1}
        <div class="space-y-4">
          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="label" for="w-name">Display name</label>
              <input id="w-name" class="input" placeholder="OpenRouter, DeepSeek, Anthropic…" bind:value={form.name} />
            </div>
            <div>
              <label class="label" for="w-proto">Protocol</label>
              <select id="w-proto" class="input" bind:value={form.protocol}>
                <option value="openai">OpenAI-compatible</option>
                <option value="anthropic">Anthropic-compatible</option>
              </select>
            </div>
          </div>

          <div>
            <label class="label" for="w-base">Base URL</label>
            <input id="w-base" class="input font-mono !text-[13px]" placeholder="https://openrouter.ai/api/v1" bind:value={form.baseUrl} />
          </div>

          <div>
            <label class="label" for="w-key">API key</label>
            <input id="w-key" class="input font-mono !text-[13px]" type="password" autocomplete="off" placeholder="sk-or-v1-…" bind:value={form.apiKey} />
            <p class="mt-1.5 flex items-center gap-1.5 text-[11px] text-muted">
              {#if editing && form.clearKey}
                <ShieldAlert size={12} class="text-warn" /> The stored key will be removed on save.
              {:else}
                <ShieldCheck size={12} class="text-ok" /> {editing ? "Leave blank to keep the stored key." : "Stored in the OS keychain when available."}
              {/if}
            </p>
            {#if editing}
              <label class="mt-2 inline-flex cursor-pointer items-center gap-2 text-xs text-muted">
                <input type="checkbox" class="accent-accent" bind:checked={form.clearKey} /> Remove stored API key
              </label>
            {/if}
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="label" for="w-account"><Building2 size={11} class="mr-1 inline" /> Account</label>
              <input id="w-account" class="input" placeholder="e.g. personal, agency-team" bind:value={form.account} />
              <p class="mt-1 text-[11px] text-muted">Reference name when you add multiple accounts of the same provider.</p>
            </div>
            <div>
              <label class="label" for="w-tag"><Tag size={11} class="mr-1 inline" /> Tag</label>
              <input id="w-tag" class="input" placeholder="e.g. production, research, cheap" bind:value={form.tag} />
              <p class="mt-1 text-[11px] text-muted">Free-form label for grouping and filtering on the provider card.</p>
            </div>
          </div>

          <div>
            <label class="label" for="w-notes">Notes <span class="normal-case tracking-normal">(optional)</span></label>
            <input id="w-notes" class="input" placeholder="e.g. paid credits expire monthly…" bind:value={form.notes} />
          </div>

          <label class="flex cursor-pointer items-center gap-2.5 rounded-[8px] border border-line bg-surface2/50 px-3.5 py-3 text-sm">
            <input type="checkbox" class="accent-accent" bind:checked={form.enabled} />
            <span class="font-medium">Enabled</span>
            <span class="text-xs text-muted">— disabled providers are skipped by the auto router</span>
          </label>

          <label class="flex cursor-pointer items-center gap-2.5 rounded-[8px] border border-line bg-surface2/50 px-3.5 py-3 text-sm">
            <input type="checkbox" class="accent-accent" bind:checked={form.manualRetry} />
            <span class="font-medium">Manual retry only</span>
            <span class="text-xs text-muted">— when this provider fails, retry the same model with waits and never fall back to another model/provider</span>
          </label>

          {#if testOk === true}
            <div class="flex items-center gap-2.5 rounded-[8px] border border-ok/25 bg-oksoft px-3.5 py-2.5 text-[13px] text-ok">
              <CircleCheck size={16} /> Connection OK — the provider answered with a model list.
            </div>
          {:else if testOk === false}
            <div class="flex items-start gap-2.5 rounded-[8px] border border-bad/25 bg-badsoft px-3.5 py-2.5 text-[13px] text-bad">
              <CircleX size={16} class="mt-0.5 shrink-0" />
              <span class="break-words">Connection failed: {testError}</span>
            </div>
          {/if}
        </div>

      {:else if step === 2}
        <div class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 text-[13px] text-muted">
              <Sparkles size={14} class="text-accent" />
              {#if loadingOptions}
                Loading models from provider…
              {:else}
                {options.length} available · <span class="font-medium text-ink">{selectedTotal} selected</span>
              {/if}
            </div>
            <div class="flex items-center gap-1.5">
              <button class="btn-secondary btn-sm" onclick={selectVisible} disabled={loadingOptions || filtered.length === 0}>Select visible</button>
              <button class="btn-secondary btn-sm" onclick={clearSelection} disabled={selectedTotal === 0}>Clear</button>
              <button class="btn-secondary btn-sm" onclick={loadOptions} disabled={loadingOptions}>
                <LoaderCircle size={13} class={loadingOptions ? "animate-spin" : "hidden"} /> Refresh list
              </button>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <div class="relative min-w-[200px] flex-1">
              <Search size={15} class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted" />
              <input class="input !py-2 !pl-9" placeholder="Search models… e.g. claude, deepseek, gpt-4o" bind:value={search} />
            </div>
            <select class="input !w-36 !py-2" bind:value={filter} aria-label="Capability filter">
              <option value="all">All models</option>
              <option value="vision">Vision</option>
              <option value="thinking">Thinking</option>
              <option value="tools">Tools</option>
              <option value="free">Free / unpriced</option>
            </select>
            <label class="flex cursor-pointer items-center gap-1.5 text-xs text-muted">
              <input type="checkbox" class="accent-accent" bind:checked={hideAdded} /> Hide already added
            </label>
          </div>

          {#if loadingOptions}
            <div class="flex flex-col items-center justify-center gap-2 rounded-[8px] border border-dashed border-line py-14 text-sm text-muted">
              <LoaderCircle size={22} class="animate-spin" />
              Fetching model catalog…
            </div>
          {:else if optionsError}
            <div class="flex items-start gap-2.5 rounded-[8px] border border-bad/25 bg-badsoft px-3.5 py-3 text-[13px] text-bad">
              <CircleX size={16} class="mt-0.5 shrink-0" />
              <div class="flex-1">
                <div class="font-medium">Could not fetch models</div>
                <div class="mt-0.5 break-words opacity-90">{optionsError}</div>
                <button class="btn-secondary btn-sm mt-2" onclick={loadOptions}>Try again</button>
              </div>
            </div>
          {:else if filtered.length === 0}
            <div class="flex flex-col items-center gap-2 rounded-[8px] border border-dashed border-line py-14 text-center text-sm text-muted">
              <ListFilter size={22} class="opacity-60" />
              {options.length === 0 ? "This provider did not return any models." : "No models match your search or filter."}
            </div>
          {:else}
            <div class="max-h-[46vh] overflow-y-auto rounded-[8px] border border-line">
              <table class="w-full">
                <thead class="sticky top-0 z-10 border-b border-line bg-surface2">
                  <tr>
                    <th class="th w-9"></th>
                    <th class="th">Model</th>
                    <th class="th">Capabilities</th>
                    <th class="th">Context</th>
                    <th class="th text-right">Price / 1M</th>
                  </tr>
                </thead>
                <tbody>
                  {#each filtered as m (m.id)}
                    <tr
                      class="cursor-pointer border-b border-line/60 last:border-0 transition {m.alreadyAdded ? 'opacity-55' : ''} {selected[m.id] ? 'bg-accentsoft/50' : 'hover:bg-surface2/60'}"
                      onclick={() => !m.alreadyAdded && toggle(m.id)}
                    >
                      <td class="td !py-2.5">
                        <span class="flex h-4 w-4 items-center justify-center rounded-[4px] border transition {selected[m.id] ? 'border-accent bg-accent text-surface' : 'border-linestrong bg-surface'}">
                          {#if selected[m.id]}<Check size={12} />{/if}
                        </span>
                      </td>
                      <td class="td !py-2.5">
                        <div class="font-mono text-[12px] font-medium text-ink">{m.id}</div>
                        {#if m.displayName && m.displayName !== m.id}
                          <div class="text-[11px] text-muted">{m.displayName}</div>
                        {/if}
                        {#if m.alreadyAdded}
                          <div class="mt-0.5 text-[10px] font-medium uppercase tracking-wide text-ok">already added</div>
                        {/if}
                      </td>
                      <td class="td !py-2.5">
                        <div class="flex flex-wrap gap-1">
                          {#if m.vision}<span class="chip-violet"><Eye size={11} />vision</span>{/if}
                          {#if m.thinking}<span class="chip-info"><Brain size={11} />thinking</span>{/if}
                          {#if m.tools}<span class="chip-ok"><Wrench size={11} />tools</span>{/if}
                          {#if !m.vision && !m.thinking && !m.tools}<span class="chip-neutral">text</span>{/if}
                        </div>
                      </td>
                      <td class="td num !py-2.5 text-xs text-muted">{m.context ? `${Math.round(m.context / 1000)}k` : "—"}</td>
                      <td class="td num !py-2.5 text-right text-xs text-muted">
                        {#if m.inputPrice > 0 || m.outputPrice > 0}
                          {formatCost(m.inputPrice)} / {formatCost(m.outputPrice)}
                        {:else}
                          <span class="text-ok">free</span>
                        {/if}
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
            <p class="text-[11px] text-muted">
              Selected models are added and enabled. Capabilities, limits and pricing are auto-detected — edit them anytime on the Models screen.
            </p>
          {/if}
        </div>

      {:else if step === 3}
        <div class="space-y-4">
          {#if importedIds.length === 0}
            <div class="flex flex-col items-center gap-2 rounded-[8px] border border-dashed border-line py-12 text-center">
              <CircleDot size={22} class="text-muted" />
              <div class="text-sm font-medium">No models imported in this step</div>
              <p class="max-w-sm text-xs text-muted">You can add models later from the provider card or the Models screen.</p>
            </div>
          {:else}
            <div class="flex flex-wrap items-center justify-between gap-2">
              <p class="text-[13px] text-muted">
                Imported <span class="font-medium text-ink">{importedIds.length}</span> models. Send a tiny test prompt to confirm each one works, or skip validation.
              </p>
              <button class="btn-secondary btn-sm" onclick={validateAll} disabled={validatingAll}>
                {#if validatingAll}<LoaderCircle size={13} class="animate-spin" />{:else}<PlugZap size={13} />{/if}
                Validate all
              </button>
            </div>
            <div class="space-y-2">
              {#each importedIds as id (id)}
                {@const r = results[id]}
                <div class="flex items-center gap-3 rounded-[8px] border border-line bg-surface px-3.5 py-2.5">
                  <div class="min-w-0 flex-1">
                    <div class="truncate font-mono text-[12px] font-medium text-ink">{id}</div>
                    {#if validating[id]}
                      <div class="mt-0.5 flex items-center gap-1.5 text-[11px] text-muted"><LoaderCircle size={11} class="animate-spin" /> Testing model…</div>
                    {:else if r}
                      <div class="mt-0.5 flex items-center gap-1.5 text-[11px] {r.ok ? 'text-ok' : 'text-bad'}">
                        {#if r.ok}<CircleCheck size={12} />{:else}<CircleX size={12} />{/if}
                        <span class="break-words">{r.message}</span>
                        {#if r.latencyMs > 0}<span class="text-muted"> · {r.latencyMs} ms</span>{/if}
                      </div>
                    {:else}
                      <div class="mt-0.5 text-[11px] text-muted">Not validated yet</div>
                    {/if}
                  </div>
                  {#if r?.ok}
                    <span class="chip-ok">working</span>
                  {:else if r}
                    <span class="chip-bad">failed</span>
                  {/if}
                  <button class="btn-secondary btn-sm" onclick={() => validate(id)} disabled={validating[id] || validatingAll}>
                    {validating[id] ? "Testing…" : r ? "Retry" : "Validate"}
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <!-- Footer -->
    <div class="flex items-center justify-between gap-2 border-t border-line bg-surface2/40 px-6 py-3.5">
      <div class="flex items-center gap-2">
        {#if step === 1}
          <button class="btn-secondary" onclick={testConnection} disabled={testing || !form.baseUrl}>
            {#if testing}<LoaderCircle size={15} class="animate-spin" />{:else}<PlugZap size={15} />{/if}
            {testing ? "Testing…" : "Test connection"}
          </button>
        {:else if step === 2}
          <button class="btn-secondary" onclick={() => (step = 1)} disabled={importing}><ArrowLeft size={15} /> Back</button>
        {/if}
      </div>
      <div class="flex items-center gap-2">
        {#if step === 1}
          <button class="btn-secondary" onclick={onclose} disabled={saving}>Cancel</button>
          <button class="btn-primary" onclick={saveAndContinue} disabled={saving || !form.name || !form.baseUrl}>
            {saving ? "Saving…" : "Save & pick models"} <ArrowRight size={15} />
          </button>
        {:else if step === 2}
          <button class="btn-secondary" onclick={() => (selected = {})} disabled={selectedTotal === 0 || importing}>Skip importing</button>
          <button class="btn-primary" onclick={importAndContinue} disabled={importing || loadingOptions}>
            {#if importing}<LoaderCircle size={15} class="animate-spin" />{/if}
            {selectedTotal === 0 ? "Continue" : `Import ${selectedTotal} & continue`} <ArrowRight size={15} />
          </button>
        {:else}
          <button class="btn-secondary" onclick={finish} disabled={validatingAll}>Skip validation</button>
          <button class="btn-primary" onclick={finish} disabled={validatingAll}><Check size={15} /> Finish</button>
        {/if}
      </div>
    </div>
  </div>
</div>
