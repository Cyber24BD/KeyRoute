<script lang="ts">
  import { onDestroy } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type {
    ExportResult,
    ImportPreview,
    ImportResult,
    SectionSelection,
  } from "../../../bindings/keyroute/internal/backup/models";
  import ImportPreviewModal from "./ImportPreviewModal.svelte";
  import {
    ArchiveRestore,
    CircleCheck,
    Download,
    Eye,
    EyeOff,
    FileKey,
    FolderOpen,
    Info,
    LoaderCircle,
    Lock,
    ShieldAlert,
    ShieldCheck,
    TriangleAlert,
    Upload,
  } from "lucide-svelte";
  import { errorMessage } from "../format";
  import { toasts } from "../toast.svelte";
  import {
    SECTION_DEFS,
    allSelected,
    clearDependents,
    cloneSelection,
    countSummary,
    defaultBackupName,
    depsMet,
    formatBackupBytes,
    importSummaryText,
    missingDependencies,
    passwordStrength,
    runeLength,
    selectedExportCount,
  } from "../backup";

  let { bare = false }: { bare?: boolean } = $props();

  // ---------------------------------------------------------------------------
  // Export
  // ---------------------------------------------------------------------------
  let exportSections = $state<SectionSelection>(allSelected());
  let exportPath = $state("");
  let exportPassword = $state("");
  let exportConfirm = $state("");
  let showExportPassword = $state(false);
  let exporting = $state(false);
  let exportResult = $state<ExportResult | null>(null);

  const exportStrength = $derived(passwordStrength(exportPassword));
  const exportLongEnough = $derived(runeLength(exportPassword) >= 12);
  const exportPasswordsMatch = $derived(exportConfirm.length > 0 && exportConfirm === exportPassword);
  const exportPasswordMismatch = $derived(exportConfirm.length > 0 && exportConfirm !== exportPassword);
  const exportSectionCount = $derived(selectedExportCount(exportSections));
  const canExport = $derived(
    !exporting &&
      exportPath !== "" &&
      exportSectionCount > 0 &&
      exportLongEnough &&
      exportPasswordsMatch,
  );
  const exportStarted = $derived(exportPath !== "" || exportPassword !== "" || exportConfirm !== "");
  const exportBlockReason = $derived.by(() => {
    if (exporting) return "";
    if (exportSectionCount === 0) return "Select at least one section to export.";
    if (exportPassword.length === 0) return "Enter a backup password.";
    if (!exportLongEnough) return "Use at least 12 characters for the password.";
    if (exportConfirm.length === 0) return "Confirm the backup password.";
    if (!exportPasswordsMatch) return "The passwords do not match.";
    if (!exportPath) return "Choose where to save the backup.";
    return "";
  });

  function toggleExportSection(key: keyof SectionSelection, checked: boolean) {
    exportSections[key] = checked;
    if (!checked) clearDependents(exportSections, key);
  }

  async function pickExportPath() {
    try {
      const path = await AppService.PickBackupExportPath(defaultBackupName());
      if (!path) return;
      exportPath = path;
      exportResult = null;
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function doExport() {
    if (!canExport) return;
    exporting = true;
    exportResult = null;
    try {
      const res = await AppService.ExportBackup(
        exportPath,
        exportPassword,
        cloneSelection(exportSections),
      );
      exportResult = res;
      exportPassword = "";
      exportConfirm = "";
      showExportPassword = false;
      toasts.success("Encrypted backup saved");
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      exporting = false;
    }
  }

  // ---------------------------------------------------------------------------
  // Import
  // ---------------------------------------------------------------------------
  let importPath = $state("");
  let importPassword = $state("");
  let showImportPassword = $state(false);
  let previewing = $state(false);
  let preview = $state<ImportPreview | null>(null);
  let applying = $state(false);
  let importResult = $state<ImportResult | null>(null);

  const canPreview = $derived(!previewing && importPath !== "" && importPassword.length > 0);

  function cancelPendingPreview() {
    if (!preview) return;
    const token = preview.token;
    preview = null;
    void AppService.CancelBackupImport(token).catch(() => {});
  }

  onDestroy(() => {
    if (preview) {
      const token = preview.token;
      preview = null;
      void AppService.CancelBackupImport(token).catch(() => {});
    }
  });

  async function pickImportFile() {
    if (previewing || applying) return;
    try {
      const path = await AppService.PickBackupImportPath();
      if (!path) return;
      cancelPendingPreview();
      importPath = path;
      importPassword = "";
      showImportPassword = false;
      importResult = null;
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function doPreview() {
    if (!canPreview) return;
    cancelPendingPreview();
    previewing = true;
    importResult = null;
    try {
      const p = await AppService.PreviewBackupImport(importPath, importPassword);
      preview = p;
      importPassword = "";
      showImportPassword = false;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      previewing = false;
    }
  }

  async function confirmImport(sections: SectionSelection, placement: "append" | "top") {
    if (!preview || applying) return;
    const token = preview.token;
    applying = true;
    try {
      const res = await AppService.ApplyBackupImport(token, {
        sections: cloneSelection(sections),
        modelPlacement: placement,
      });
      preview = null;
      importResult = res;
      toasts.success(`Import complete: ${importSummaryText(res.summary)}`);
    } catch (e) {
      // Apply consumes the preview token regardless of outcome.
      preview = null;
      toasts.error(errorMessage(e));
    } finally {
      applying = false;
    }
  }

  function closePreview() {
    if (applying) return;
    cancelPendingPreview();
  }
</script>

<section class="card p-6">
  {#if !bare}
    <div class="flex items-start gap-3">
      <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-violetsoft text-violet">
        <ArchiveRestore size={17} />
      </div>
      <div>
        <h2 class="text-sm font-semibold tracking-[-0.01em]">Backup &amp; restore</h2>
        <p class="mt-0.5 text-xs leading-relaxed text-muted">
          Export your KeyRoute setup to one strongly encrypted file, or restore from a backup with a dry-run preview before anything is written.
        </p>
      </div>
    </div>
  {/if}

  <div class="grid gap-5 lg:grid-cols-2 {bare ? '' : 'mt-5'}">
    <!-- Export -->
    <form
      class="flex flex-col rounded-[10px] border border-line bg-surface2/30 p-4"
      onsubmit={(e) => {
        e.preventDefault();
        void doExport();
      }}
    >
      <div class="flex items-start gap-2.5">
        <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-accentsoft text-accent">
          <Download size={15} />
        </span>
        <div>
          <h3 class="text-[13px] font-semibold tracking-[-0.01em]">Export encrypted backup</h3>
          <p class="mt-0.5 text-[11px] leading-relaxed text-muted">
            Provider and local API keys are inside the file, so it is always encrypted with your password.
          </p>
        </div>
      </div>

      <fieldset class="mt-4">
        <legend class="label">Include sections</legend>
        <div class="grid gap-2 sm:grid-cols-2">
          {#each SECTION_DEFS as s (s.key)}
            {@const disabled = !depsMet(exportSections, s.key)}
            {@const missing = missingDependencies(exportSections, s.key)}
            <label
              class="flex items-start gap-2 rounded-lg border px-2.5 py-2 text-[13px] transition
                {exportSections[s.key] ? 'border-accent/35 bg-accentsoft/50' : 'border-line bg-surface'}
                {disabled ? 'cursor-not-allowed opacity-50' : 'cursor-pointer'}"
              title={disabled ? `Requires ${missing.join(" + ")}` : s.hint}
            >
              <input
                type="checkbox"
                class="mt-0.5 accent-accent"
                checked={exportSections[s.key]}
                disabled={disabled}
                onchange={(e) => toggleExportSection(s.key, (e.currentTarget as HTMLInputElement).checked)}
              />
              <span class="min-w-0">
                <span class="block font-medium leading-tight text-ink">{s.label}</span>
                <span class="mt-0.5 block text-[11px] leading-tight text-muted">
                  {disabled ? `Requires ${missing.join(" + ")}` : s.hint}
                </span>
              </span>
            </label>
          {/each}
        </div>
      </fieldset>

      <div class="mt-4">
        <label class="label" for="backup-export-password">Backup password</label>
        <div class="relative">
          <input
            id="backup-export-password"
            class="input !pr-10"
            type={showExportPassword ? "text" : "password"}
            autocomplete="new-password"
            placeholder="At least 12 characters"
            bind:value={exportPassword}
          />
          <button
            type="button"
            class="absolute right-1.5 top-1/2 -translate-y-1/2 rounded-md p-1.5 text-muted transition hover:bg-surface2 hover:text-ink"
            onclick={() => (showExportPassword = !showExportPassword)}
            aria-label={showExportPassword ? "Hide password" : "Show password"}
            title={showExportPassword ? "Hide password" : "Show password"}
          >
            {#if showExportPassword}<EyeOff size={15} />{:else}<Eye size={15} />{/if}
          </button>
        </div>
        <div class="mt-2 flex items-center gap-2">
          <div class="flex flex-1 gap-1" aria-hidden="true">
            {#each [0, 1, 2, 3] as i (i)}
              <span class="h-1 flex-1 rounded-full {i < exportStrength.score ? exportStrength.barClass : 'bg-line'}"></span>
            {/each}
          </div>
          <span class="min-w-[74px] text-right text-[11px] font-medium {exportStrength.textClass}">{exportStrength.label}</span>
        </div>
        <p class="mt-1 text-[11px] leading-relaxed text-muted">Use 12+ characters mixing letters, numbers and symbols.</p>
      </div>

      <div class="mt-3">
        <label class="label" for="backup-export-confirm">Confirm password</label>
        <input
          id="backup-export-confirm"
          class="input"
          type={showExportPassword ? "text" : "password"}
          autocomplete="new-password"
          placeholder="Repeat the backup password"
          bind:value={exportConfirm}
        />
        {#if exportPasswordsMatch}
          <p class="mt-1 flex items-center gap-1 text-[11px] text-ok"><CircleCheck size={12} /> Passwords match</p>
        {:else if exportPasswordMismatch}
          <p class="mt-1 text-[11px] text-bad">Passwords do not match.</p>
        {/if}
      </div>

      <div class="mt-3 flex items-start gap-2 rounded-lg border border-warn/25 bg-warnsoft px-3 py-2 text-[11px] leading-relaxed text-warn">
        <ShieldAlert size={14} class="mt-0.5 shrink-0" />
        <span>There is no password recovery. If you lose this password, the backup cannot be restored.</span>
      </div>

      <div class="mt-4">
        <span class="label">Save to</span>
        <div class="flex flex-col gap-2 sm:flex-row">
          <div class="min-w-0 flex-1 break-all rounded-[8px] border border-line bg-surface px-3.5 py-2.5 font-mono text-[11px] leading-relaxed {exportPath ? 'text-ink2' : 'text-muted'}">
            {exportPath || "No file chosen"}
          </div>
          <button type="button" class="btn-secondary shrink-0" onclick={pickExportPath}>
            <FolderOpen size={14} /> Choose file…
          </button>
        </div>
      </div>

      {#if exportResult}
        <div class="mt-4 rounded-xl border border-ok/25 bg-oksoft px-3.5 py-3 text-xs">
          <div class="flex items-start gap-2">
            <CircleCheck size={15} class="mt-0.5 shrink-0 text-ok" />
            <div class="min-w-0">
              <p class="font-medium text-ok">Encrypted backup saved</p>
              <p class="mt-0.5 break-all font-mono text-[11px] text-ink2">{exportResult.path}</p>
              <p class="mt-1 text-[11px] leading-relaxed text-muted">
                {formatBackupBytes(exportResult.bytes)} · {countSummary(exportResult.counts) || "no records"}
              </p>
            </div>
          </div>
          {#if exportResult.warnings?.length}
            <ul class="mt-2 space-y-1 border-t border-ok/20 pt-2 text-[11px] leading-relaxed text-warn">
              {#each exportResult.warnings as w, i (i)}
                <li class="flex items-start gap-1.5">
                  <TriangleAlert size={12} class="mt-0.5 shrink-0" /><span>{w}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}

      <div class="mt-4 flex flex-wrap items-center gap-3">
        <button type="submit" class="btn-accent" disabled={!canExport}>
          {#if exporting}<LoaderCircle size={15} class="animate-spin" />{:else}<Lock size={15} />{/if}
          {exporting ? "Encrypting…" : "Export backup"}
        </button>
        {#if exportStarted && !exporting && exportBlockReason}
          <span class="text-[11px] leading-relaxed text-warn">{exportBlockReason}</span>
        {/if}
      </div>
      <p class="mt-2 text-[11px] leading-relaxed text-muted">
        Protected with Argon2id key derivation and AES-256-GCM authenticated encryption.
      </p>
    </form>

    <!-- Import -->
    <div class="flex flex-col rounded-[10px] border border-line bg-surface2/30 p-4">
      <div class="flex items-start gap-2.5">
        <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-infosoft text-info">
          <Upload size={15} />
        </span>
        <div>
          <h3 class="text-[13px] font-semibold tracking-[-0.01em]">Import from backup</h3>
          <p class="mt-0.5 text-[11px] leading-relaxed text-muted">
            Choose a backup, unlock it with its password, then review every change before applying.
          </p>
        </div>
      </div>

      <form
        class="mt-4 space-y-4"
        onsubmit={(e) => {
          e.preventDefault();
          void doPreview();
        }}
      >
        <div>
          <span class="label">Backup file</span>
          <div class="flex flex-col gap-2 sm:flex-row">
            <div class="min-w-0 flex-1 break-all rounded-[8px] border border-line bg-surface px-3.5 py-2.5 font-mono text-[11px] leading-relaxed {importPath ? 'text-ink2' : 'text-muted'}">
              {importPath || "No backup file selected"}
            </div>
            <button type="button" class="btn-secondary shrink-0" onclick={pickImportFile}>
              <FileKey size={14} /> Choose file…
            </button>
          </div>
        </div>

        <div>
          <label class="label" for="backup-import-password">Backup password</label>
          <div class="relative">
            <input
              id="backup-import-password"
              class="input !pr-10"
              type={showImportPassword ? "text" : "password"}
              autocomplete="off"
              placeholder="Password used when exporting"
              bind:value={importPassword}
            />
            <button
              type="button"
              class="absolute right-1.5 top-1/2 -translate-y-1/2 rounded-md p-1.5 text-muted transition hover:bg-surface2 hover:text-ink"
              onclick={() => (showImportPassword = !showImportPassword)}
              aria-label={showImportPassword ? "Hide password" : "Show password"}
              title={showImportPassword ? "Hide password" : "Show password"}
            >
              {#if showImportPassword}<EyeOff size={15} />{:else}<Eye size={15} />{/if}
            </button>
          </div>
          <p class="mt-1 text-[11px] leading-relaxed text-muted">
            Used only to decrypt and verify this file. Nothing is stored.
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <button type="submit" class="btn-primary" disabled={!canPreview}>
            {#if previewing}<LoaderCircle size={15} class="animate-spin" />{:else}<ShieldCheck size={15} />{/if}
            {previewing ? "Decrypting & checking…" : "Decrypt & preview"}
          </button>
          <span class="text-[11px] leading-relaxed text-muted">Nothing changes until you confirm the preview.</span>
        </div>
      </form>

      <div class="mt-4 flex items-start gap-2 rounded-lg border border-info/25 bg-infosoft px-3 py-2 text-[11px] leading-relaxed text-ink2">
        <Info size={14} class="mt-0.5 shrink-0 text-info" />
        <span>Duplicate providers, models, keys and history entries are detected automatically and skipped — existing data is never overwritten.</span>
      </div>

      {#if importResult}
        <div class="mt-4 rounded-xl border border-ok/25 bg-oksoft px-3.5 py-3 text-xs">
          <div class="flex items-start gap-2">
            <CircleCheck size={15} class="mt-0.5 shrink-0 text-ok" />
            <div class="min-w-0">
              <p class="font-medium text-ok">Import complete</p>
              <p class="mt-0.5 text-[11px] leading-relaxed text-ink2">{importSummaryText(importResult.summary)}</p>
              {#if importResult.summary.skipped > 0}
                <p class="mt-0.5 text-[11px] text-muted">
                  {importResult.summary.skipped} duplicate or unavailable item{importResult.summary.skipped === 1 ? "" : "s"} skipped.
                </p>
              {/if}
              {#if importResult.summary.models > 0}
                <p class="mt-0.5 text-[11px] text-muted">
                  {importResult.modelPlacement === "top"
                    ? "New models placed before existing models in routing order."
                    : "New models appended after existing models in routing order."}
                </p>
              {/if}
            </div>
          </div>
          {#if importResult.warnings?.length}
            <ul class="mt-2 space-y-1 border-t border-ok/20 pt-2 text-[11px] leading-relaxed text-warn">
              {#each importResult.warnings as w, i (i)}
                <li class="flex items-start gap-1.5">
                  <TriangleAlert size={12} class="mt-0.5 shrink-0" /><span>{w}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}
    </div>
  </div>
</section>

{#if preview}
  {#key preview.token}
    <ImportPreviewModal
      preview={preview}
      applying={applying}
      onCancel={closePreview}
      onConfirm={confirmImport}
    />
  {/key}
{/if}
