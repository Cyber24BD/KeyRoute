<script lang="ts">
  import { untrack } from "svelte";
  import type { ImportPreview, SectionSelection } from "../../../bindings/keyroute/internal/backup/models";
  import Modal from "./Modal.svelte";
  import { Info, LoaderCircle, TriangleAlert } from "lucide-svelte";
  import { formatDate } from "../format";
  import {
    IMPORT_SECTION_DEFS,
    clearDependents,
    cloneSelection,
    formatBackupBytes,
    missingDependencies,
    previewNewTotal,
    previewSkippedTotal,
    sectionLabel,
    sectionPlan,
  } from "../backup";

  let {
    preview,
    applying,
    onCancel,
    onConfirm,
  }: {
    preview: ImportPreview;
    applying: boolean;
    onCancel: () => void;
    onConfirm: (sections: SectionSelection, placement: "append" | "top") => void;
  } = $props();

  let sections = $state<SectionSelection>(untrack(() => cloneSelection(preview.present)));
  let placement = $state<string>(untrack(() => (preview.modelPlacementDefault === "top" ? "top" : "append")));

  const newTotal = $derived(previewNewTotal(preview, sections));
  const skippedTotal = $derived(previewSkippedTotal(preview));
  const modelAdds = $derived(sectionPlan(preview, "models").add);
  const metadataLine = $derived.by(() => {
    const m = preview.metadata;
    const created = m.createdAt ? formatDate(m.createdAt) : "unknown date";
    const app = m.appVersion ? `KeyRoute ${m.appVersion}` : "KeyRoute";
    return `${app} · ${created} · schema v${m.schemaVersion} · format v${m.formatVersion} · ${formatBackupBytes(preview.fileSize)}`;
  });

  function toggleSection(key: keyof SectionSelection, checked: boolean) {
    sections[key] = checked;
    if (!checked) clearDependents(sections, key);
  }

  function confirm() {
    if (applying || newTotal === 0) return;
    onConfirm(cloneSelection(sections), placement === "top" ? "top" : "append");
  }
</script>

<Modal title="Review import" subtitle={metadataLine} onclose={onCancel} wide>
  <div class="space-y-4">
    {#if preview.settingsPresent}
      <div class="flex items-start gap-2 rounded-xl border border-info/25 bg-infosoft px-3.5 py-2.5 text-xs leading-relaxed text-ink2">
        <Info size={14} class="mt-0.5 shrink-0 text-info" />
        <span>{preview.settingsNote || "Settings in this backup are kept for reference only and are not applied on import."}</span>
      </div>
    {/if}

    <div>
      <div class="mb-2 flex items-center justify-between gap-3">
        <h3 class="text-xs font-semibold uppercase tracking-[0.1em] text-muted">Sections to import</h3>
        <span class="text-[11px] text-muted">{newTotal} new item{newTotal === 1 ? "" : "s"} selected</span>
      </div>
      <div class="divide-y divide-line overflow-hidden rounded-xl border border-line bg-surface">
        {#each IMPORT_SECTION_DEFS as s (s.key)}
          {#if preview.present[s.key]}
            {@const plan = sectionPlan(preview, s.key)}
            {@const missing = missingDependencies(sections, s.key)}
            {@const disabled = missing.length > 0}
            <label
              class="flex items-start gap-3 px-3.5 py-2.5 text-[13px] transition
                {disabled ? 'cursor-not-allowed opacity-50' : 'cursor-pointer hover:bg-surface2/60'}"
            >
              <input
                type="checkbox"
                class="mt-0.5 accent-accent"
                checked={sections[s.key]}
                disabled={disabled}
                onchange={(e) => toggleSection(s.key, (e.currentTarget as HTMLInputElement).checked)}
              />
              <span class="min-w-0 flex-1">
                <span class="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span class="font-medium text-ink">{s.label}</span>
                  {#if plan.add > 0}
                    <span class="chip-info">+{plan.add} new</span>
                  {/if}
                  {#if plan.duplicate > 0}
                    <span class="chip-warn">{plan.duplicate} duplicate{plan.duplicate === 1 ? "" : "s"} skipped</span>
                  {/if}
                  {#if plan.skipped > 0}
                    <span class="chip-warn">{plan.skipped} unavailable skipped</span>
                  {/if}
                  {#if plan.total === 0}
                    <span class="chip-neutral">nothing in file</span>
                  {/if}
                  {#if disabled}
                    <span class="chip-neutral">requires {missing.join(" + ")}</span>
                  {/if}
                </span>
                <span class="mt-0.5 block text-[11px] text-muted">{s.hint}</span>
              </span>
            </label>
          {/if}
        {/each}
      </div>
      <p class="mt-1.5 text-[11px] leading-relaxed text-muted">
        Unchecking a parent section also unchecks its dependent sections. Existing KeyRoute data is never overwritten.
      </p>
    </div>

    {#if preview.present.models}
      <div class="rounded-xl border border-line bg-surface p-3.5">
        <label class="label" for="import-model-placement">New models' routing position</label>
        <select
          id="import-model-placement"
          class="input"
          bind:value={placement}
          disabled={!sections.models || modelAdds === 0}
        >
          <option value="append">Append after existing models (default)</option>
          <option value="top">Place at the top, before existing models</option>
        </select>
        <p class="mt-1.5 text-[11px] leading-relaxed text-muted">
          {#if !sections.models}
            Select Models above to choose where new models go.
          {:else if modelAdds === 0}
            No new models in this backup — existing models keep their order.
          {:else if placement === "top"}
            New models will be inserted before existing models in auto-routing order.
          {:else}
            New models will be appended after existing models in auto-routing order.
          {/if}
        </p>
      </div>
    {/if}

    {#if preview.warnings?.length}
      <div class="rounded-xl border border-warn/25 bg-warnsoft px-3.5 py-3 text-xs">
        <p class="flex items-center gap-1.5 font-medium text-warn">
          <TriangleAlert size={14} /> Warnings
        </p>
        <ul class="mt-1.5 list-disc space-y-1 pl-4 text-[11px] leading-relaxed text-ink2">
          {#each preview.warnings as w, i (i)}
            <li>{w}</li>
          {/each}
        </ul>
      </div>
    {/if}

    {#if preview.duplicates?.length}
      <div>
        <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-xs font-semibold uppercase tracking-[0.1em] text-muted">Skipped items</h3>
          <span class="text-[11px] text-muted">
            {skippedTotal} item{skippedTotal === 1 ? "" : "s"} will not be imported
          </span>
        </div>
        <div class="max-h-44 overflow-y-auto rounded-xl border border-line bg-surface">
          <ul class="divide-y divide-line">
            {#each preview.duplicates as d, i (i)}
              <li class="flex items-start gap-2.5 px-3.5 py-2 text-xs">
                <span class="chip-neutral mt-0.5 shrink-0">{sectionLabel(d.section)}</span>
                <span class="min-w-0 flex-1">
                  <span class="block truncate font-medium text-ink2" title={d.name}>{d.name}</span>
                  <span class="mt-0.5 block text-[11px] leading-snug text-muted">{d.reason}</span>
                </span>
              </li>
            {/each}
          </ul>
        </div>
        {#if skippedTotal > preview.duplicates.length}
          <p class="mt-1.5 text-[11px] text-muted">
            Showing the first {preview.duplicates.length} of {skippedTotal} skipped items.
          </p>
        {/if}
      </div>
    {/if}
  </div>

  {#snippet footer()}
    <span class="text-[11px] leading-snug text-muted">
      {#if applying}
        Writing changes atomically…
      {:else if newTotal === 0}
        Nothing new to import — duplicates and unavailable items are skipped.
      {:else}
        {newTotal} new item{newTotal === 1 ? "" : "s"} will be added. Nothing changes until you confirm.
      {/if}
    </span>
    <div class="flex shrink-0 gap-2">
      <button type="button" class="btn-secondary" onclick={onCancel} disabled={applying}>Cancel</button>
      <button type="button" class="btn-accent" onclick={confirm} disabled={applying || newTotal === 0}>
        {#if applying}<LoaderCircle size={15} class="animate-spin" />{/if}
        {applying
          ? "Importing…"
          : newTotal === 0
            ? "Nothing to import"
            : `Import ${newTotal} item${newTotal === 1 ? "" : "s"}`}
      </button>
    </div>
  {/snippet}
</Modal>
