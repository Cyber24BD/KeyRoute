<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { CleanupPreview } from "../../../bindings/keyroute/models";
  import type { CleanupSelection, CleanupResult } from "../../../bindings/keyroute/internal/store/models";
  import Modal from "./Modal.svelte";
  import {
    Trash2, RefreshCw, TriangleAlert, LoaderCircle, RotateCcw, ShieldAlert,
    Database, HardDrive, Eraser,
  } from "lucide-svelte";
  import { errorMessage, formatNumber } from "../format";
  import { toasts } from "../toast.svelte";

  let { bare = false }: { bare?: boolean } = $props();

  type SectionKey = keyof CleanupSelection;

  const SECTION_DEFS: {
    key: SectionKey;
    label: string;
    hint: string;
    countKey: keyof CleanupPreview["counts"];
  }[] = [
    { key: "providers", label: "Providers", hint: "Provider configs, API keys (keychain) and their models & credits", countKey: "providers" },
    { key: "models", label: "Models", hint: "Model entries, capability flags, pricing and routing order", countKey: "models" },
    { key: "credits", label: "Provider credits", hint: "Manual top-up records", countKey: "credits" },
    { key: "apiKeys", label: "Local API keys", hint: "kr_local_… keys and keychain entries; projects are detached", countKey: "apiKeys" },
    { key: "projects", label: "OpenCode projects", hint: "Saved project folders and generated config links", countKey: "projects" },
    { key: "usage", label: "Usage history", hint: "Lifetime token, cost and message counters", countKey: "usage" },
    { key: "logs", label: "Request logs", hint: "Recent request history shown on the Logs screen", countKey: "logs" },
    { key: "attempts", label: "Routing attempts", hint: "Per-request fallback/retry attempt details", countKey: "attempts" },
    { key: "notifications", label: "Notifications", hint: "In-app alerts and warnings", countKey: "notifications" },
    { key: "settings", label: "Settings & preferences", hint: "Theme, auto mode and other synced preferences reset to defaults (sync login and local port kept)", countKey: "settings" },
  ];

  function emptySelection(): CleanupSelection {
    return {
      providers: false, models: false, credits: false, apiKeys: false, projects: false,
      settings: false, usage: false, logs: false, attempts: false, notifications: false,
    };
  }

  let preview = $state<CleanupPreview | null>(null);
  let loading = $state(true);
  let busy = $state(false);
  let selection = $state<CleanupSelection>(emptySelection());

  type PendingKind = "selected" | "all" | "settings" | "factory";
  let pending = $state<PendingKind | null>(null);
  let confirmInput = $state("");

  const counts = $derived(preview?.counts);

  function formatBytes(n: number): string {
    if (!n) return "0 B";
    const units = ["B", "KB", "MB", "GB"];
    let v = n;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
    return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
  }

  function effectiveSelection(): CleanupSelection {
    const sel = { ...selection };
    // Deleting providers cascades their models and credits; reflect that in the
    // confirmation summary and backend selection.
    if (sel.providers) {
      sel.models = true;
      sel.credits = true;
    }
    return sel;
  }

  const selectedDefs = $derived.by(() => {
    const sel = effectiveSelection();
    return SECTION_DEFS.filter((d) => sel[d.key] && counts && (counts[d.countKey] ?? 0) > 0);
  });

  const selectedItems = $derived(
    selectedDefs.reduce((sum, d) => sum + (counts?.[d.countKey] ?? 0), 0)
  );

  const totalItems = $derived(counts ? Object.values(counts).reduce((a, b) => a + (b ?? 0), 0) : 0);

  const requiredText = $derived(
    pending === "selected" || pending === "all" ? "DELETE" : pending === "factory" ? "RESET" : ""
  );

  const canConfirm = $derived.by(() => {
    if (!pending || busy) return false;
    if (pending === "selected" && selectedDefs.length === 0) return false;
    if (requiredText) return confirmInput.trim().toUpperCase() === requiredText;
    return true;
  });

  async function load() {
    try {
      preview = await AppService.GetCleanupPreview();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  function toggle(key: SectionKey) {
    if ((counts?.[key] ?? 0) === 0) return;
    // Models and credits are included automatically while providers are
    // selected, so toggling them directly would have no visible effect.
    if (selection.providers && (key === "models" || key === "credits")) return;
    // Type-safe flip over the selected key.
    selection = { ...selection, [key]: !selection[key] };
  }

  function start(kind: PendingKind) {
    if (kind === "selected" && selectedDefs.length === 0) return;
    confirmInput = "";
    pending = kind;
  }

  function cancel() {
    if (busy) return;
    pending = null;
    confirmInput = "";
  }

  async function execute() {
    if (!pending || !canConfirm) return;
    const kind = pending;
    busy = true;
    try {
      let res: CleanupResult;
      if (kind === "selected") {
        res = await AppService.CleanupData(effectiveSelection());
      } else if (kind === "all") {
        res = await AppService.DeleteAllData();
      } else if (kind === "settings") {
        res = await AppService.ResetSettings();
      } else {
        res = await AppService.FactoryReset();
      }
      const deleted = Object.values(res.deleted ?? {}).reduce((a, b) => a + (b ?? 0), 0);
      toasts.success(`Removed ${formatNumber(deleted)} item${deleted === 1 ? "" : "s"}.`);
      for (const warning of res.warnings ?? []) {
        toasts.error(warning);
      }
      pending = null;
      confirmInput = "";
      selection = emptySelection();
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  const modalTitle = $derived.by(() => {
    switch (pending) {
      case "selected": return "Delete selected data";
      case "all": return "Delete all data";
      case "settings": return "Reset settings";
      case "factory": return "Factory reset this PC";
      default: return "";
    }
  });

  const confirmLabel = $derived.by(() => {
    switch (pending) {
      case "selected": return "Delete selected";
      case "all": return "Delete all data";
      case "settings": return "Reset settings";
      case "factory": return "Factory reset";
      default: return "";
    }
  });
</script>

<section class="card p-6">
  {#if bare}
    <div class="flex justify-end">
      <button class="btn-secondary !h-9 text-xs" onclick={load} disabled={loading || busy}>
        <RefreshCw size={14} class={loading ? "animate-spin" : ""} /> Refresh
      </button>
    </div>
  {:else}
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-badsoft text-bad">
          <Eraser size={17} />
        </div>
        <div>
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Cleaning &amp; reset</h2>
          <p class="mt-0.5 max-w-2xl text-xs leading-relaxed text-muted">
            Delete selected data sections, wipe all app data, reset settings or factory-reset this PC.
            Deletions remove API keys from the OS keychain and, when cloud sync is connected, are queued to remove the same records on your other PCs.
          </p>
        </div>
      </div>
      <button class="btn-secondary !h-9 text-xs" onclick={load} disabled={loading || busy}>
        <RefreshCw size={14} class={loading ? "animate-spin" : ""} /> Refresh
      </button>
    </div>
  {/if}

  {#if loading && !preview}
    <div class="mt-4 text-xs text-muted">Loading data summary…</div>
  {:else if preview}
    <div class="mt-5 grid gap-3 sm:grid-cols-3">
      <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
        <div class="eyebrow flex items-center gap-1.5"><Database size={12} /> Total records</div>
        <div class="num mt-1 text-lg font-semibold text-ink">{formatNumber(totalItems)}</div>
      </div>
      <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
        <div class="eyebrow flex items-center gap-1.5"><HardDrive size={12} /> Database size</div>
        <div class="num mt-1 text-lg font-semibold text-ink">{formatBytes(preview.databaseBytes)}</div>
      </div>
      <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
        <div class="eyebrow">Cloud sync</div>
        <div class="mt-1 text-[13px] font-medium {preview.syncConfigured ? 'text-ok' : 'text-muted'}">
          {preview.syncConfigured ? "Connected — deletions sync to other PCs" : "Not connected — local only"}
        </div>
      </div>
    </div>

    <div class="mt-5">
      <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 class="text-xs font-semibold uppercase tracking-[0.1em] text-muted">Related sections</h3>
        {#if selectedDefs.length > 0}
          <span class="text-[11px] text-muted">{formatNumber(selectedItems)} item{selectedItems === 1 ? "" : "s"} selected</span>
        {/if}
      </div>
      <div class="divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
        {#each SECTION_DEFS as s (s.key)}
          {@const count = counts?.[s.countKey] ?? 0}
          {@const disabled = count === 0}
          {@const implied = s.key !== "providers" && selection.providers && (s.key === "models" || s.key === "credits")}
          <label
            class="flex items-start gap-3 px-3.5 py-2.5 text-[13px] transition
              {disabled ? 'cursor-not-allowed opacity-50' : 'cursor-pointer hover:bg-surface2/60'}"
          >
            <input
              type="checkbox"
              class="mt-0.5 accent-bad"
              checked={selection[s.key] || implied}
              disabled={disabled || implied}
              onchange={() => toggle(s.key)}
            />
            <span class="min-w-0 flex-1">
              <span class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span class="font-medium text-ink">{s.label}</span>
                <span class="chip-neutral num">{formatNumber(count)}</span>
                {#if implied}
                  <span class="chip-bad">included with providers</span>
                {/if}
              </span>
              <span class="mt-0.5 block text-[11px] text-muted">{s.hint}</span>
            </span>
          </label>
        {/each}
      </div>
    </div>

    <div class="mt-5 flex flex-wrap items-center gap-2">
      <button class="btn-danger !h-9" onclick={() => start("selected")} disabled={busy || selectedDefs.length === 0}>
        <Trash2 size={14} /> Delete selected
      </button>
      <button class="btn-secondary !h-9 text-bad" onclick={() => start("settings")} disabled={busy || (counts?.settings ?? 0) === 0}>
        <RotateCcw size={14} /> Reset settings
      </button>
      <span class="mx-1 hidden h-5 w-px bg-line sm:block"></span>
      <button class="btn-secondary !h-9 text-bad" onclick={() => start("all")} disabled={busy || totalItems === 0}>
        <Trash2 size={14} /> Delete all data
      </button>
      <button class="btn-danger !h-9 ml-auto" onclick={() => start("factory")} disabled={busy}>
        <ShieldAlert size={14} /> Factory reset
      </button>
    </div>
    <p class="mt-2 text-[11px] leading-relaxed text-muted">
      Selecting Providers automatically includes its Models and Provider credits. Settings reset keeps your sync login and the local port.
      A factory reset disconnects cloud sync and wipes local data, secrets and sync state; cloud records are kept unless you use Delete all data while connected.
    </p>
  {/if}
</section>

{#if pending}
  <Modal title={modalTitle} onclose={cancel}>
    <div class="space-y-3 text-[13px] leading-relaxed text-ink2">
      {#if pending === "selected"}
        <div class="flex items-start gap-2 rounded-xl border border-bad/25 bg-badsoft px-3.5 py-2.5 text-bad">
          <TriangleAlert size={15} class="mt-0.5 shrink-0" />
          <div>
            <div class="font-semibold">This permanently deletes the selected sections.</div>
            <div class="mt-0.5 text-[12px]">This cannot be undone. Export a backup first if you might need this data.</div>
          </div>
        </div>
        <ul class="divide-y divide-line rounded-xl border border-line bg-surface text-[12px]">
          {#each selectedDefs as d (d.key)}
            <li class="flex items-center justify-between gap-3 px-3.5 py-2">
              <span>{d.label}</span>
              <span class="num chip-neutral">{formatNumber(counts?.[d.countKey] ?? 0)}</span>
            </li>
          {/each}
        </ul>
        {#if preview?.syncConfigured}
          <p class="text-xs text-muted">Cloud sync is connected: these deletions will also be pushed to your Supabase account and removed on your other PCs on their next sync.</p>
        {/if}
      {:else if pending === "all"}
        <div class="flex items-start gap-2 rounded-xl border border-bad/25 bg-badsoft px-3.5 py-2.5 text-bad">
          <TriangleAlert size={15} class="mt-0.5 shrink-0" />
          <div>
            <div class="font-semibold">This permanently deletes all KeyRoute data on this PC.</div>
            <div class="mt-0.5 text-[12px]">Providers, API keys, models, projects, credits, notifications, usage history, logs, routing attempts and settings will be removed.</div>
          </div>
        </div>
        {#if preview?.syncConfigured}
          <p class="text-xs leading-relaxed text-muted">
            Cloud sync stays connected. Every synced record in your Supabase project (including data uploaded by your other PCs) will be marked deleted so your other PCs clear it too on their next sync.
          </p>
        {:else}
          <p class="text-xs leading-relaxed text-muted">Cloud sync is not connected, so only local data is removed.</p>
        {/if}
      {:else if pending === "settings"}
        <p>Theme, auto mode and other synced preferences will reset to their defaults. Providers, keys, models, projects, history, sync login and the local port are kept.</p>
        {#if preview?.syncConfigured}
          <p class="text-xs text-muted">Reset preferences will also sync to your other PCs.</p>
        {/if}
      {:else if pending === "factory"}
        <div class="flex items-start gap-2 rounded-xl border border-bad/25 bg-badsoft px-3.5 py-2.5 text-bad">
          <TriangleAlert size={15} class="mt-0.5 shrink-0" />
          <div>
            <div class="font-semibold">This resets this PC like a fresh install.</div>
            <div class="mt-0.5 text-[12px]">All local data, API keys in the OS keychain, sync login and sync state will be removed. This cannot be undone.</div>
          </div>
        </div>
        <p class="text-xs leading-relaxed text-muted">
          Records already stored in your Supabase cloud account are <span class="font-medium text-ink2">not</span> deleted by a factory reset.
          If you want to erase cloud data too, use <span class="font-medium text-ink2">Delete all data</span> while sync is connected.
        </p>
      {/if}

      {#if requiredText}
        <div>
          <label class="label" for="cleanup-confirm">Type <span class="font-mono font-semibold text-bad">{requiredText}</span> to confirm</label>
          <input
            id="cleanup-confirm"
            class="input font-mono uppercase tracking-[0.08em]"
            placeholder={requiredText}
            autocomplete="off"
            bind:value={confirmInput}
            disabled={busy}
          />
        </div>
      {/if}
    </div>

    {#snippet footer()}
      <span class="text-[11px] leading-snug text-muted">
        {#if pending === "settings"}
          Preferences return to defaults.
        {:else}
          Destructive action — no undo.
        {/if}
      </span>
      <div class="flex shrink-0 gap-2">
        <button type="button" class="btn-secondary" onclick={cancel} disabled={busy}>Cancel</button>
        <button type="button" class="btn-danger" onclick={execute} disabled={!canConfirm}>
          {#if busy}<LoaderCircle size={15} class="animate-spin" />{/if}
          {busy ? "Working…" : confirmLabel}
        </button>
      </div>
    {/snippet}
  </Modal>
{/if}
