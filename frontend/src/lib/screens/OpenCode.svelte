<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { APIKey, Project, Model } from "../../../bindings/keyroute/internal/store/models";
  import type { OpenCodePreview, OpenCodeWriteResult } from "../../../bindings/keyroute/models";
  import PageHeader from "../components/PageHeader.svelte";
  import Modal from "../components/Modal.svelte";
  import {
    Plus, KeyRound, FolderOpen, RefreshCw, Trash2, Copy, Check, Eye, EyeOff, LoaderCircle,
    Terminal, ArrowLeft, ArrowRight, CircleCheck, CircleX, X, Route, FolderSearch,
  } from "lucide-svelte";
  import { errorMessage, formatDate, formatCost, formatNumber } from "../format";
  import { toasts } from "../toast.svelte";

  let keys = $state<APIKey[]>([]);
  let projects = $state<Project[]>([]);
  let models = $state<Model[]>([]);
  let loading = $state(true);
  let endpoint = $state("http://127.0.0.1:11435/v1");

  let newKeyName = $state("");
  let creatingKey = $state(false);
  let revealed = $state<Record<number, string>>({});
  let copiedId = $state<number | null>(null);
  let copiedRaw = $state<string>("");

  async function load() {
    loading = true;
    try {
      const [k, p, m, status] = await Promise.all([
        AppService.ListAPIKeys(),
        AppService.ListProjects(),
        AppService.ListModels(),
        AppService.GetStatus(),
      ]);
      keys = k ?? [];
      projects = p ?? [];
      models = m ?? [];
      endpoint = status.openaiBaseUrl;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  async function copyText(text: string, id?: number) {
    try {
      await navigator.clipboard.writeText(text);
      if (id !== undefined) {
        copiedId = id;
        setTimeout(() => (copiedId = null), 1500);
      }
      copiedRaw = text;
      setTimeout(() => (copiedRaw = ""), 3000);
      toasts.success("Copied to clipboard");
    } catch {
      toasts.error("Clipboard is unavailable in this webview.");
    }
  }

  async function createKey() {
    if (!newKeyName.trim()) {
      toasts.error("Enter a key name");
      return;
    }
    creatingKey = true;
    try {
      const [k, raw] = await AppService.CreateAPIKey(newKeyName.trim());
      createdKey = { id: k.id, name: k.name, raw };
      newKeyName = "";
      await load();
      toasts.success(`API key "${k.name}" created`);
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      creatingKey = false;
    }
  }

  let createdKey = $state<{ id: number; name: string; raw: string } | null>(null);

  async function reveal(k: APIKey) {
    if (revealed[k.id]) {
      const next = { ...revealed };
      delete next[k.id];
      revealed = next;
      return;
    }
    try {
      const raw = await AppService.RevealAPIKey(k.id);
      revealed = { ...revealed, [k.id]: raw };
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function deleteKey(k: APIKey) {
    if (!confirm(`Delete API key "${k.name}"? Usage history is kept; the key stops working immediately.`)) return;
    try {
      await AppService.DeleteAPIKey(k.id);
      await load();
      toasts.success("API key deleted");
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function openFolder(p: Project) {
    try {
      await AppService.OpenProjectFolder(p.folder);
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function regenerate(p: Project) {
    try {
      const res = await AppService.RegenerateProject(p.id);
      toasts.success(`opencode.json regenerated${res.backup ? " (backup: " + res.backup + ")" : ""}`);
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function deleteProject(p: Project) {
    if (!confirm(`Remove "${p.name}" from KeyRoute? The opencode.json file stays in the folder.`)) return;
    try {
      await AppService.DeleteProject(p.id);
      await load();
      toasts.success("Project removed");
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  // ---------------------------------------------------------------------------
  // Project wizard
  // ---------------------------------------------------------------------------
  let wizardOpen = $state(false);
  let step = $state<1 | 2 | 3>(1);
  let wName = $state("");
  let wFolder = $state("");
  let picking = $state(false);
  let wSelected = $state<Record<string, boolean>>({ auto: true });
  let wSearch = $state("");
  let wDefault = $state("auto");
  let wKeyMode = $state<"new" | "existing" | "manual" | "reuse">("new");
  let wKeyId = $state<number>(0);
  let wNewKeyName = $state("");
  let wManualKey = $state("");
  let preview = $state<OpenCodePreview | null>(null);
  let previewing = $state(false);
  let writing = $state(false);
  let writeResult = $state<OpenCodeWriteResult | null>(null);

  function openWizard() {
    wizardOpen = true;
    step = 1;
    wName = "";
    wFolder = "";
    wSelected = { auto: true };
    wSearch = "";
    wDefault = "auto";
    wKeyMode = keys.length > 0 ? "new" : "new";
    wKeyId = keys[0]?.id ?? 0;
    wNewKeyName = "";
    wManualKey = "";
    preview = null;
    writeResult = null;
  }

  async function pickFolder() {
    picking = true;
    try {
      const dir = await AppService.PickProjectFolder();
      if (dir) {
        wFolder = dir;
        if (!wName) {
          const parts = dir.replace(/\\/g, "/").split("/").filter(Boolean);
          wName = parts[parts.length - 1] ?? "Project";
        }
      }
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      picking = false;
    }
  }

  let dupCounts = $derived.by(() => {
    const counts: Record<string, number> = {};
    for (const m of models) counts[m.upstreamModelId] = (counts[m.upstreamModelId] ?? 0) + 1;
    return counts;
  });

  function localIdFor(m: Model): string {
    return (dupCounts[m.upstreamModelId] ?? 1) > 1 ? `${m.providerName}/${m.upstreamModelId}` : m.upstreamModelId;
  }

  let filteredModels = $derived.by(() => {
    const q = wSearch.trim().toLowerCase();
    if (!q) return models;
    return models.filter((m) =>
      m.upstreamModelId.toLowerCase().includes(q) ||
      m.displayName.toLowerCase().includes(q) ||
      m.providerName.toLowerCase().includes(q)
    );
  });

  let selectedKeys = $derived(Object.entries(wSelected).filter(([, v]) => v).map(([k]) => k));
  function optionsForSelection(selected: Record<string, boolean>) {
    const out: { value: string; label: string }[] = [];
    for (const [sel, on] of Object.entries(selected)) {
      if (!on) continue;
      if (sel === "auto") {
        out.push({ value: "auto", label: "auto — KeyRoute fallback routing" });
      } else {
        const m = models.find((x) => String(x.id) === sel);
        if (m) out.push({ value: localIdFor(m), label: localIdFor(m) });
      }
    }
    return out;
  }
  let defaultOptions = $derived(optionsForSelection(wSelected));

  function ensureDefaultValid(selected: Record<string, boolean>) {
    const opts = optionsForSelection(selected);
    if (!opts.some((o) => o.value === wDefault)) {
      wDefault = opts[0]?.value ?? "";
    }
  }

  function toggleModel(key: string) {
    const next = { ...wSelected, [key]: !wSelected[key] };
    wSelected = next;
    ensureDefaultValid(next);
  }

  function selectVisibleModels() {
    const next = { ...wSelected };
    for (const m of filteredModels) next[String(m.id)] = true;
    wSelected = next;
    ensureDefaultValid(next);
  }

  function resetSelection() {
    wSelected = { auto: true };
    wDefault = "auto";
  }

  function selectedValues(): string[] {
    return selectedKeys;
  }

  async function goToPreview() {
    if (!wFolder.trim()) {
      toasts.error("Choose the project folder first");
      return;
    }
    if (selectedKeys.length === 0) {
      toasts.error("Select at least one model");
      return;
    }
    previewing = true;
    try {
      ensureDefaultValid(wSelected);
      const apiKeyOverride = wKeyMode === "manual" ? wManualKey.trim() : "";
      preview = await AppService.PreviewOpenCodeConfig(
        wFolder.trim(),
        wKeyMode === "existing" ? wKeyId : 0,
        apiKeyOverride,
        wDefault,
        selectedValues()
      );
      step = 3;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      previewing = false;
    }
  }

  async function writeConfig() {
    writing = true;
    try {
      const apiKeyOverride = wKeyMode === "manual" ? wManualKey.trim() : "";
      const res = await AppService.WriteOpenCodeProject(
        wName.trim(),
        wFolder.trim(),
        wKeyMode === "existing" ? wKeyId : 0,
        wKeyMode === "new",
        wNewKeyName.trim(),
        apiKeyOverride,
        wDefault,
        selectedValues()
      );
      writeResult = res;
      await load();
      toasts.success("opencode.json written");
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      writing = false;
    }
  }

  function closeWizard() {
    wizardOpen = false;
  }
</script>

<PageHeader
  eyebrow="Integrations"
  title="OpenCode"
  subtitle={`Generate a ready-to-use opencode.json for any project folder. Requests go to ${endpoint} and are attributed per API key.`}
>
  {#snippet actions()}
    <button class="btn-secondary" onclick={load}><RefreshCw size={15} class={loading ? "animate-spin" : ""} /> Refresh</button>
    <button class="btn-accent" onclick={openWizard}><Plus size={16} /> New project config</button>
  {/snippet}
</PageHeader>

<div class="space-y-5">
  <!-- Local API keys -->
  <section class="card overflow-hidden">
    <div class="flex flex-wrap items-end justify-between gap-3 border-b border-line px-5 py-4">
      <div>
        <div class="flex items-center gap-2">
          <KeyRound size={16} class="text-accent" />
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Local API keys</h2>
          {#if keys.length > 0}<span class="chip-ok">{keys.length} active</span>{/if}
        </div>
        <p class="mt-0.5 text-xs text-muted">
          {#if keys.length > 0}
            The local endpoint now requires a Bearer key on <code class="font-mono">/v1/*</code>. Keys are still reusable across projects.
          {:else}
            No keys yet — the local endpoint is open. Create a key to attribute usage per project.
          {/if}
        </p>
      </div>
      <div class="flex items-center gap-2">
        <input class="input !h-9 !w-52 !py-1.5" placeholder="Key name (e.g. School Management)" bind:value={newKeyName} />
        <button class="btn-accent" onclick={createKey} disabled={creatingKey || !newKeyName.trim()}>
          {#if creatingKey}<LoaderCircle size={15} class="animate-spin" />{:else}<Plus size={15} />{/if} Create key
        </button>
      </div>
    </div>

    {#if createdKey}
      <div class="flex flex-wrap items-center gap-3 border-b border-ok/25 bg-oksoft/60 px-5 py-3">
        <CircleCheck size={16} class="text-ok" />
        <div class="min-w-0 flex-1">
          <div class="text-[13px] font-semibold text-ink">New key "{createdKey.name}" — copy it now</div>
          <div class="truncate font-mono text-xs text-ink2">{createdKey.raw}</div>
        </div>
        <button class="btn-secondary btn-sm" onclick={() => copyText(createdKey!.raw)}><Copy size={13} /> Copy</button>
        <button class="btn-ghost btn-sm" onclick={() => (createdKey = null)}><X size={13} /></button>
      </div>
    {/if}

    {#if keys.length === 0}
      <div class="px-5 py-8 text-center text-sm text-muted">No API keys yet.</div>
    {:else}
      <div class="overflow-x-auto">
        <table class="w-full">
          <thead class="border-b border-line bg-surface2/60">
            <tr>
              <th class="th">Name</th><th class="th">Key</th><th class="th">Projects</th>
              <th class="th text-right">Requests</th><th class="th text-right">Tokens</th><th class="th text-right">Cost est.</th>
              <th class="th">Last used</th><th class="th w-28"></th>
            </tr>
          </thead>
          <tbody>
            {#each keys as k (k.id)}
              <tr class="border-b border-line/70 last:border-0 hover:bg-surface2/40">
                <td class="td font-medium">{k.name}</td>
                <td class="td">
                  <div class="flex items-center gap-1.5">
                    <code class="font-mono text-[11px] text-muted">{revealed[k.id] ?? k.prefix}</code>
                    <button class="btn-ghost !h-6 !w-6 !px-0" onclick={() => reveal(k)} title={revealed[k.id] ? "Hide" : "Reveal"} aria-label="Reveal key">
                      {#if revealed[k.id]}<EyeOff size={13} />{:else}<Eye size={13} />{/if}
                    </button>
                    {#if revealed[k.id]}
                      <button class="btn-ghost !h-6 !w-6 !px-0" onclick={() => copyText(revealed[k.id], k.id)} title="Copy" aria-label="Copy key">
                        {#if copiedId === k.id}<Check size={13} class="text-ok" />{:else}<Copy size={13} />{/if}
                      </button>
                    {/if}
                  </div>
                </td>
                <td class="td num text-right">{k.projectCount}</td>
                <td class="td num text-right">{formatNumber(k.requests)}</td>
                <td class="td num text-right">{formatNumber(k.totalTokens)}</td>
                <td class="td num text-right">{formatCost(k.costEstimate)}</td>
                <td class="td text-xs text-muted">{k.lastUsedAt ? formatDate(k.lastUsedAt) : "never"}</td>
                <td class="td text-right">
                  <button class="btn-danger !h-7 !w-7 !px-0" onclick={() => deleteKey(k)} title="Delete key" aria-label="Delete key"><Trash2 size={14} /></button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </section>

  <!-- Projects -->
  <section>
    <div class="mb-3 flex items-center gap-2">
      <Terminal size={16} class="text-muted" />
      <h2 class="text-sm font-semibold tracking-[-0.01em]">Project configs</h2>
      <span class="chip-neutral">{projects.length}</span>
    </div>
    {#if projects.length === 0}
      <div class="card flex flex-col items-center px-8 py-12 text-center">
        <div class="flex h-12 w-12 items-center justify-center rounded-[10px] bg-accentsoft text-accent"><Terminal size={22} /></div>
        <h3 class="mt-3 text-base font-semibold">No OpenCode projects yet</h3>
        <p class="mt-1 max-w-md text-sm text-muted">Pick a project folder (e.g. “school-management”), choose which models to expose, and KeyRoute writes <code class="font-mono">opencode.json</code> with a project API key.</p>
        <button class="btn-accent mt-4" onclick={openWizard}><Plus size={16} /> New project config</button>
      </div>
    {:else}
      <div class="grid gap-3 md:grid-cols-2">
        {#each projects as p (p.id)}
          <article class="card p-4">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <h3 class="truncate text-[15px] font-semibold tracking-[-0.01em]">{p.name}</h3>
                <div class="mt-0.5 truncate font-mono text-[11px] text-muted" title={p.folder}>{p.folder}</div>
              </div>
              <span class="chip-accent shrink-0"><Route size={11} />{p.defaultModel || "auto"}</span>
            </div>
            <div class="mt-3 flex flex-wrap gap-1.5">
              <span class="chip-neutral">{(p.modelIds ?? []).length} models</span>
              {#if p.apiKeyName}<span class="chip-info"><KeyRound size={11} />{p.apiKeyName}</span>{/if}
              <span class="chip-neutral">{formatDate(p.updatedAt)}</span>
            </div>
            <div class="mt-3 flex items-center gap-1.5">
              <button class="btn-secondary btn-sm" onclick={() => openFolder(p)}><FolderOpen size={13} /> Folder</button>
              <button class="btn-secondary btn-sm" onclick={() => regenerate(p)}><RefreshCw size={13} /> Regenerate</button>
              <button class="btn-danger ml-auto" onclick={() => deleteProject(p)}><Trash2 size={13} /> Remove</button>
            </div>
          </article>
        {/each}
      </div>
    {/if}
  </section>
</div>

{#if wizardOpen}
  <div class="modal-backdrop">
    <button class="absolute inset-0 h-full w-full cursor-default" tabindex="-1" aria-label="Close" onclick={() => !writing && closeWizard()}></button>
    <div class="modal-panel relative flex max-h-[92vh] w-full max-w-2xl flex-col overflow-hidden !p-0" role="dialog" aria-modal="true" aria-label="New OpenCode project">
      <div class="flex items-center justify-between gap-4 border-b border-line px-6 py-4">
        <div class="min-w-0">
          <div class="eyebrow">OpenCode project</div>
          <h2 class="mt-0.5 truncate text-[17px] font-semibold tracking-[-0.01em]">{wName || "New project config"}</h2>
        </div>
        <div class="flex items-center gap-1.5">
          {#each [{ n: 1, l: "Folder" }, { n: 2, l: "Models" }, { n: 3, l: "API key & write" }] as s, i (s.n)}
            <div class="flex items-center gap-1.5">
              <div class="flex items-center gap-1.5 rounded-[6px] px-2 py-1 {step === s.n ? 'bg-accentsoft text-accent' : step > s.n ? 'text-ok' : 'text-muted'}">
                <span class="flex h-4.5 w-4.5 items-center justify-center rounded-full border text-[10px] font-semibold {step === s.n ? 'border-accent/50 text-accent' : step > s.n ? 'border-ok/40 text-ok' : 'border-line'}">
                  {#if step > s.n}<Check size={11} />{:else}{s.n}{/if}
                </span>
                <span class="text-xs font-medium">{s.l}</span>
              </div>
              {#if i < 2}<span class="h-px w-4 bg-line"></span>{/if}
            </div>
          {/each}
          <button class="btn-ghost ml-1 !h-8 !w-8 !px-0" onclick={closeWizard} aria-label="Close"><X size={17} /></button>
        </div>
      </div>

      <div class="min-h-0 flex-1 overflow-y-auto px-6 py-5">
        {#if step === 1}
          <div class="space-y-4">
            <div>
              <label class="label" for="oc-folder">Project folder</label>
              <div class="flex gap-2">
                <input id="oc-folder" class="input font-mono !text-[12px]" placeholder="/home/you/projects/school-management" bind:value={wFolder} />
                <button class="btn-secondary shrink-0" onclick={pickFolder} disabled={picking}>
                  {#if picking}<LoaderCircle size={15} class="animate-spin" />{:else}<FolderSearch size={15} />{/if} Choose folder
                </button>
              </div>
              <p class="mt-1.5 text-[11px] text-muted">opencode.json is written here. An existing file is merged (other providers are kept).</p>
            </div>
            <div>
              <label class="label" for="oc-name">Project name</label>
              <input id="oc-name" class="input" placeholder="School Management" bind:value={wName} />
            </div>
          </div>
        {:else if step === 2}
          <div class="space-y-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="text-[13px] text-muted"><span class="font-medium text-ink">{selectedKeys.length}</span> selected</div>
              <div class="flex items-center gap-1.5">
                <button class="btn-secondary btn-sm" onclick={selectVisibleModels}>Select visible</button>
                <button class="btn-secondary btn-sm" onclick={resetSelection}>Reset</button>
              </div>
            </div>
            <div class="relative">
              <input class="input !py-2" placeholder="Search models…" bind:value={wSearch} />
            </div>
            <div class="max-h-[42vh] overflow-y-auto rounded-[8px] border border-line">
              <table class="w-full">
                <thead class="sticky top-0 z-10 border-b border-line bg-surface2">
                  <tr><th class="th w-9"></th><th class="th">Model</th><th class="th">Provider</th><th class="th">Capabilities</th></tr>
                </thead>
                <tbody>
                  <tr class="cursor-pointer border-b border-line/60 {wSelected['auto'] ? 'bg-accentsoft/50' : 'hover:bg-surface2/60'}" onclick={() => toggleModel("auto")}>
                    <td class="td !py-2.5">
                      <span class="flex h-4 w-4 items-center justify-center rounded-[4px] border {wSelected['auto'] ? 'border-accent bg-accent text-surface' : 'border-linestrong bg-surface'}">
                        {#if wSelected['auto']}<Check size={12} />{/if}
                      </span>
                    </td>
                    <td class="td !py-2.5"><span class="font-mono text-[12px] font-medium">auto</span></td>
                    <td class="td !py-2.5 text-xs text-muted">KeyRoute</td>
                    <td class="td !py-2.5"><span class="chip-accent">fallback routing</span></td>
                  </tr>
                  {#each filteredModels as m (m.id)}
                    {@const key = String(m.id)}
                    <tr class="cursor-pointer border-b border-line/60 last:border-0 {wSelected[key] ? 'bg-accentsoft/50' : 'hover:bg-surface2/60'}" onclick={() => toggleModel(key)}>
                      <td class="td !py-2.5">
                        <span class="flex h-4 w-4 items-center justify-center rounded-[4px] border {wSelected[key] ? 'border-accent bg-accent text-surface' : 'border-linestrong bg-surface'}">
                          {#if wSelected[key]}<Check size={12} />{/if}
                        </span>
                      </td>
                      <td class="td !py-2.5">
                        <div class="font-mono text-[12px] font-medium">{localIdFor(m)}</div>
                        {#if m.displayName && m.displayName !== m.upstreamModelId}<div class="text-[11px] text-muted">{m.displayName}</div>{/if}
                      </td>
                      <td class="td !py-2.5 text-xs text-muted">{m.providerName}</td>
                      <td class="td !py-2.5">
                        <div class="flex flex-wrap gap-1">
                          {#if m.supportsVision}<span class="chip-violet">vision</span>{/if}
                          {#if m.supportsThinking}<span class="chip-info">thinking</span>{/if}
                          {#if m.supportsTools}<span class="chip-ok">tools</span>{/if}
                        </div>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
            <div>
              <label class="label" for="oc-default">Default model</label>
              <select id="oc-default" class="input" bind:value={wDefault}>
                {#each defaultOptions as o (o.value)}
                  <option value={o.value}>{o.label}</option>
                {/each}
              </select>
            </div>
          </div>
        {:else if step === 3}
          {#if writeResult}
            <div class="space-y-4">
              <div class="flex items-start gap-2.5 rounded-[8px] border border-ok/25 bg-oksoft px-3.5 py-3 text-[13px] text-ok">
                <CircleCheck size={17} class="mt-0.5 shrink-0" />
                <div>
                  <div class="font-semibold">opencode.json written</div>
                  <div class="mt-0.5 break-all font-mono text-[11px]">{writeResult.filePath}</div>
                  {#if writeResult.backup}<div class="mt-1 text-[11px] text-muted">Backup of invalid JSON: {writeResult.backup}</div>{/if}
                </div>
              </div>
              {#if writeResult.newApiKey}
                <div class="rounded-[8px] border border-warn/30 bg-warnsoft/60 px-3.5 py-3">
                  <div class="text-[13px] font-semibold text-ink">Project API key created — copy it now</div>
                  <div class="mt-1 break-all font-mono text-xs text-ink2">{writeResult.newApiKey}</div>
                  <button class="btn-secondary btn-sm mt-2" onclick={() => copyText(writeResult!.newApiKey)}><Copy size={13} /> Copy key</button>
                </div>
              {/if}
              <p class="text-xs text-muted">Open the folder and run OpenCode — it picks up opencode.json automatically. Requests appear under Usage &amp; Value attributed to this key.</p>
            </div>
          {:else}
            <div class="space-y-4">
              <fieldset>
                <legend class="label">API key for this project</legend>
                <div class="space-y-2">
                  <label class="flex cursor-pointer items-start gap-2.5 rounded-[8px] border border-line px-3.5 py-2.5 text-[13px] has-[:checked]:border-accent/40 has-[:checked]:bg-accentsoft/50">
                    <input type="radio" class="mt-1 accent-accent" bind:group={wKeyMode} value="new" />
                    <span>
                      <span class="font-medium">Create a new key for this project</span>
                      <span class="block text-xs text-muted">Each project gets its own key so tokens and requests are tracked separately.</span>
                      {#if wKeyMode === "new"}
                        <input class="input mt-2 !py-1.5" placeholder="Key name (defaults to project name)" bind:value={wNewKeyName} onclick={(e) => e.stopPropagation()} />
                      {/if}
                    </span>
                  </label>
                  {#if keys.length > 0}
                    <label class="flex cursor-pointer items-start gap-2.5 rounded-[8px] border border-line px-3.5 py-2.5 text-[13px] has-[:checked]:border-accent/40 has-[:checked]:bg-accentsoft/50">
                      <input type="radio" class="mt-1 accent-accent" bind:group={wKeyMode} value="existing" />
                      <span class="flex-1">
                        <span class="font-medium">Reuse an existing key</span>
                        <span class="block text-xs text-muted">Share one key across multiple projects.</span>
                        {#if wKeyMode === "existing"}
                          <select class="input mt-2 !py-1.5" bind:value={wKeyId}>
                            {#each keys as k (k.id)}<option value={k.id}>{k.name} ({k.prefix})</option>{/each}
                          </select>
                        {/if}
                      </span>
                    </label>
                  {/if}
                  <label class="flex cursor-pointer items-start gap-2.5 rounded-[8px] border border-line px-3.5 py-2.5 text-[13px] has-[:checked]:border-accent/40 has-[:checked]:bg-accentsoft/50">
                    <input type="radio" class="mt-1 accent-accent" bind:group={wKeyMode} value="manual" />
                    <span class="flex-1">
                      <span class="font-medium">Paste an existing key</span>
                      {#if wKeyMode === "manual"}
                        <input class="input mt-2 font-mono !py-1.5 !text-[12px]" placeholder="kr_local_…" bind:value={wManualKey} onclick={(e) => e.stopPropagation()} />
                      {/if}
                    </span>
                  </label>
                </div>
              </fieldset>
              <div class="flex items-center gap-2 text-xs text-muted">
                {#if previewing}<LoaderCircle size={14} class="animate-spin" /> Loading preview…{/if}
                <span>Preview (API key is masked):</span>
              </div>
              <pre class="max-h-64 overflow-auto rounded-[8px] border border-line bg-surface2/60 p-3 font-mono text-[11px] leading-relaxed">{preview?.configJson ?? ""}</pre>
              {#if preview?.fileExists}
                <div class="flex items-center gap-2 rounded-[8px] border border-warn/30 bg-warnsoft/60 px-3 py-2 text-xs text-warn">
                  <CircleX size={14} /> An opencode.json already exists in this folder — it will be merged (the KeyRoute provider is replaced/updated).
                </div>
              {/if}
            </div>
          {/if}
        {/if}
      </div>

      <div class="flex items-center justify-between gap-2 border-t border-line bg-surface2/40 px-6 py-3.5">
        <div>
          {#if step === 2}
            <button class="btn-secondary" onclick={() => (step = 1)}><ArrowLeft size={15} /> Back</button>
          {:else if step === 3 && !writeResult}
            <button class="btn-secondary" onclick={() => (step = 2)}><ArrowLeft size={15} /> Back</button>
          {/if}
        </div>
        <div class="flex items-center gap-2">
          {#if step === 1}
            <button class="btn-secondary" onclick={closeWizard}>Cancel</button>
            <button class="btn-primary" onclick={() => (step = 2)} disabled={!wFolder.trim()}>Next: models <ArrowRight size={15} /></button>
          {:else if step === 2}
            <button class="btn-secondary" onclick={closeWizard}>Cancel</button>
            <button class="btn-primary" onclick={goToPreview} disabled={previewing || selectedKeys.length === 0}>
              {#if previewing}<LoaderCircle size={15} class="animate-spin" />{/if} Next: API key <ArrowRight size={15} />
            </button>
          {:else if writeResult}
            <button class="btn-primary" onclick={closeWizard}><Check size={15} /> Done</button>
          {:else}
            <button class="btn-secondary" onclick={closeWizard}>Cancel</button>
            <button class="btn-accent" onclick={writeConfig} disabled={writing || (wKeyMode === "manual" && !wManualKey.trim())}>
              {#if writing}<LoaderCircle size={15} class="animate-spin" />{:else}<Check size={15} />{/if} Write opencode.json
            </button>
          {/if}
        </div>
      </div>
    </div>
  </div>
{/if}
