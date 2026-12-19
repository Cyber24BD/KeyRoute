<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../../bindings/keyroute/appservice";
  import type { Status } from "../../../../bindings/keyroute/models";
  import type { SyncStatus } from "../../../../bindings/keyroute/internal/sync/models";
  import PageHeader from "../../components/PageHeader.svelte";
  import type { SettingsSection } from "./types";
  import {
    Server,
    Database,
    ShieldCheck,
    ShieldAlert,
    Route,
    Cloud,
    CloudOff,
    ArchiveRestore,
    Eraser,
    ChevronRight,
    Copy,
    Check,
    CircleDot,
  } from "lucide-svelte";
  import { errorMessage, formatDate } from "../../format";
  import { toasts } from "../../toast.svelte";

  let { onOpen }: { onOpen: (page: SettingsSection) => void } = $props();

  let status = $state<Status | null>(null);
  let syncStatus = $state<SyncStatus | null>(null);
  let loading = $state(true);
  let copied = $state(false);

  async function load() {
    try {
      const [s, sync] = await Promise.all([
        AppService.GetStatus(),
        AppService.GetSyncStatus().catch(() => null),
      ]);
      status = s;
      syncStatus = sync;
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  onMount(load);

  async function copyEndpoint() {
    if (!status) return;
    try {
      await navigator.clipboard.writeText(status.openaiBaseUrl);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch {
      toasts.error("Clipboard is unavailable in this webview.");
    }
  }

  const groups: {
    label: string;
    items: {
      id: SettingsSection;
      label: string;
      description: string;
      icon: typeof Server;
      tone: string;
    }[];
  }[] = [
    {
      label: "Configuration",
      items: [
        { id: "endpoint", label: "Local server", description: "Port and endpoint", icon: Server, tone: "bg-infosoft text-info" },
        { id: "storage", label: "Storage", description: "Database and directories", icon: Database, tone: "bg-oksoft text-ok" },
        { id: "keys", label: "API key storage", description: "Keychain and fallback", icon: ShieldCheck, tone: "bg-violetsoft text-violet" },
        { id: "routing", label: "Routing & fallback", description: "Auto model and retries", icon: Route, tone: "bg-accentsoft text-accent" },
      ],
    },
    {
      label: "Data & safety",
      items: [
        { id: "sync", label: "Cloud sync", description: "Supabase sync and sessions", icon: Cloud, tone: "bg-oksoft text-ok" },
        { id: "backup", label: "Backup & restore", description: "Encrypted export and import", icon: ArchiveRestore, tone: "bg-violetsoft text-violet" },
        { id: "cleanup", label: "Cleaning & reset", description: "Delete data and reset", icon: Eraser, tone: "bg-badsoft text-bad" },
      ],
    },
  ];

  const syncValue = $derived(
    syncStatus?.configured
      ? syncStatus.syncing
        ? "Syncing…"
        : "Connected"
      : "Not connected",
  );
  const syncDetail = $derived(
    syncStatus?.configured
      ? syncStatus.lastSyncAt
        ? `Last sync ${formatDate(syncStatus.lastSyncAt)}`
        : "Auto-sync enabled"
      : "Set up Supabase",
  );
</script>

<PageHeader eyebrow="System" title="Settings" subtitle="Local server, sync, backup and data." />

<div class="grid items-start gap-5 lg:grid-cols-[minmax(0,1fr)_310px]">
  <div class="space-y-5">
    <section class="card relative overflow-hidden p-6">
      <div class="pointer-events-none absolute -right-24 -top-24 h-60 w-60 rounded-full bg-accentsoft/70 blur-3xl"></div>

      {#if status}
        <div class="relative">
          <div class="flex items-start gap-3.5">
            <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-infosoft text-info">
              <Server size={18} />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <h2 class="text-sm font-semibold tracking-[-0.01em]">Local endpoint</h2>
                <span class="chip-ok"><CircleDot size={11} /> live</span>
              </div>
              <div class="mt-2.5 flex flex-wrap items-center gap-2">
                <code class="rounded-xl border border-line bg-surface2 px-3.5 py-2 font-mono text-[14px] font-medium text-ink">{status.openaiBaseUrl}</code>
                <button class="icon-btn !h-10 !w-10" onclick={copyEndpoint} title="Copy endpoint" aria-label="Copy endpoint">
                  {#if copied}<Check size={16} class="text-ok" />{:else}<Copy size={15} />{/if}
                </button>
              </div>
              <p class="mt-2 text-xs text-muted">
                Listening on {status.host} · port <span class="num font-medium text-ink2">{status.port}</span>
              </p>
            </div>
          </div>

          <div class="mt-5 grid gap-3 sm:grid-cols-2">
            <button
              class="group flex flex-col rounded-xl border border-line bg-surface2/40 p-3.5 text-left transition hover:border-linestrong hover:bg-surface2"
              onclick={() => onOpen("endpoint")}
            >
              <span class="flex items-center justify-between gap-2">
                <span class="eyebrow flex items-center gap-1.5"><Server size={12} /> Port</span>
                <ChevronRight size={14} class="text-muted/60 transition group-hover:translate-x-0.5 group-hover:text-ink" />
              </span>
              <span class="num mt-2 block text-[17px] font-semibold leading-none text-ink">{status.port}</span>
              <span class="mt-1 block truncate text-[11px] text-muted">{status.host}</span>
            </button>

            <button
              class="group flex flex-col rounded-xl border border-line bg-surface2/40 p-3.5 text-left transition hover:border-linestrong hover:bg-surface2"
              onclick={() => onOpen("keys")}
            >
              <span class="flex items-center justify-between gap-2">
                <span class="eyebrow flex items-center gap-1.5">
                  {#if status.usingFallbackSecrets}<ShieldAlert size={12} />{:else}<ShieldCheck size={12} />{/if}
                  API keys
                </span>
                <ChevronRight size={14} class="text-muted/60 transition group-hover:translate-x-0.5 group-hover:text-ink" />
              </span>
              <span class="mt-2 block truncate text-[17px] font-semibold leading-tight text-ink">
                {status.usingFallbackSecrets ? "Local fallback" : "OS keychain"}
              </span>
              <span class="mt-1 block truncate text-[11px] text-muted">Provider secrets</span>
            </button>

            <button
              class="group flex flex-col rounded-xl border border-line bg-surface2/40 p-3.5 text-left transition hover:border-linestrong hover:bg-surface2"
              onclick={() => onOpen("routing")}
            >
              <span class="flex items-center justify-between gap-2">
                <span class="eyebrow flex items-center gap-1.5"><Route size={12} /> Auto routing</span>
                <ChevronRight size={14} class="text-muted/60 transition group-hover:translate-x-0.5 group-hover:text-ink" />
              </span>
              <span class="num mt-2 block text-[17px] font-semibold leading-none text-ink">
                {status.autoCandidates} <span class="text-[12px] font-medium text-muted">candidate{status.autoCandidates === 1 ? "" : "s"}</span>
              </span>
              <span class="mt-1 block truncate text-[11px] text-muted">Priority fallback</span>
            </button>

            <button
              class="group flex flex-col rounded-xl border border-line bg-surface2/40 p-3.5 text-left transition hover:border-linestrong hover:bg-surface2"
              onclick={() => onOpen("sync")}
            >
              <span class="flex items-center justify-between gap-2">
                <span class="eyebrow flex items-center gap-1.5">
                  {#if syncStatus?.configured}<Cloud size={12} />{:else}<CloudOff size={12} />{/if}
                  Cloud sync
                </span>
                <ChevronRight size={14} class="text-muted/60 transition group-hover:translate-x-0.5 group-hover:text-ink" />
              </span>
              <span class="mt-2 block truncate text-[17px] font-semibold leading-tight text-ink">{syncValue}</span>
              <span class="mt-1 block truncate text-[11px] text-muted">{syncDetail}</span>
            </button>
          </div>
        </div>
      {:else if loading}
        <div class="space-y-4">
          <div class="flex items-start gap-3.5">
            <div class="h-10 w-10 animate-pulse rounded-xl bg-surface2"></div>
            <div class="flex-1 space-y-2.5">
              <div class="h-4 w-32 animate-pulse rounded bg-surface2"></div>
              <div class="h-10 w-80 max-w-full animate-pulse rounded-xl bg-surface2"></div>
              <div class="h-3 w-44 animate-pulse rounded bg-surface2"></div>
            </div>
          </div>
          <div class="grid gap-3 sm:grid-cols-2">
            {#each [0, 1, 2, 3] as i (i)}
              <div class="h-[92px] animate-pulse rounded-xl bg-surface2"></div>
            {/each}
          </div>
        </div>
      {:else}
        <div class="py-10 text-center text-xs text-muted">Could not load server status.</div>
      {/if}
    </section>
  </div>

  <aside class="card p-3.5">
    {#each groups as group, i (group.label)}
      <div class={i > 0 ? "mt-4" : ""}>
        <div class="px-2.5 pb-1.5 text-[10px] font-semibold uppercase tracking-[0.16em] text-muted/80">{group.label}</div>
        <div class="space-y-0.5">
          {#each group.items as item (item.id)}
            {@const Icon = item.icon}
            <button
              class="group flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-left transition hover:bg-surface2"
              onclick={() => onOpen(item.id)}
            >
              <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg {item.tone}">
                <Icon size={15} />
              </span>
              <span class="min-w-0 flex-1">
                <span class="block text-[13px] font-medium leading-tight text-ink">{item.label}</span>
                <span class="mt-0.5 block truncate text-[11px] leading-tight text-muted">{item.description}</span>
              </span>
              <ChevronRight size={15} class="shrink-0 text-muted/70 transition group-hover:translate-x-0.5 group-hover:text-ink" />
            </button>
          {/each}
        </div>
      </div>
    {/each}
  </aside>
</div>
