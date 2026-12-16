<script lang="ts">
  import { onMount } from "svelte";
  import {
    LayoutDashboard,
    KeyRound,
    Route,
    ChartColumn,
    ScrollText,
    Settings as SettingsIcon,
    Sun,
    Moon,
    Zap,
    Terminal,
  } from "lucide-svelte";
  import Logo from "./lib/components/Logo.svelte";
  import ToastHost from "./lib/components/ToastHost.svelte";
  import NotificationsBell from "./lib/components/NotificationsBell.svelte";
  import Dashboard from "./lib/screens/Dashboard.svelte";
  import Providers from "./lib/screens/Providers.svelte";
  import Models from "./lib/screens/Models.svelte";
  import Usage from "./lib/screens/Usage.svelte";
  import Logs from "./lib/screens/Logs.svelte";
  import OpenCode from "./lib/screens/OpenCode.svelte";
  import Settings from "./lib/screens/Settings.svelte";
  import * as AppService from "../bindings/keyroute/appservice";

  type Tab = "dashboard" | "providers" | "models" | "opencode" | "usage" | "logs" | "settings";

  const tabs = [
    { section: "Overview", items: [{ id: "dashboard", label: "Dashboard", icon: LayoutDashboard }] },
    {
      section: "Configure",
      items: [
        { id: "providers", label: "Providers", icon: KeyRound },
        { id: "models", label: "Models & Auto", icon: Route },
        { id: "opencode", label: "OpenCode", icon: Terminal },
      ],
    },
    {
      section: "Insights",
      items: [
        { id: "usage", label: "Usage & Value", icon: ChartColumn },
        { id: "logs", label: "Request Logs", icon: ScrollText },
      ],
    },
    { section: "System", items: [{ id: "settings", label: "Settings", icon: SettingsIcon }] },
  ] as const;

  let tab = $state<Tab>("dashboard");
  let dark = $state(false);
  let endpoint = $state("http://127.0.0.1:11435/v1");
  let online = $state(false);
  let netOnline = $state(true);

  function applyTheme(isDark: boolean) {
    dark = isDark;
    document.documentElement.classList.toggle("dark", isDark);
    try {
      localStorage.setItem("keyroute-theme", isDark ? "dark" : "light");
    } catch {
      // ignore storage failures
    }
  }

  onMount(() => {
    let stored: string | null = null;
    try {
      stored = localStorage.getItem("keyroute-theme");
    } catch {
      stored = null;
    }
    applyTheme(stored === "dark");
    AppService.GetStatus()
      .then((s) => {
        endpoint = s.openaiBaseUrl;
        online = true;
      })
      .catch(() => (online = false));
    const netTimer = setInterval(() => {
      AppService.NetworkOnline().then((v) => (netOnline = v)).catch(() => {});
    }, 5000);
    AppService.NetworkOnline().then((v) => (netOnline = v)).catch(() => {});
    return () => clearInterval(netTimer);
  });
</script>

<div class="flex h-full min-h-screen bg-bg text-ink">
  <aside class="flex w-[248px] shrink-0 flex-col border-r border-line bg-surface">
    <div class="flex items-center gap-3 px-5 pb-4 pt-5">
      <Logo size={36} />
      <div class="min-w-0">
        <div class="text-[15px] font-semibold leading-tight tracking-[-0.01em]">KeyRoute</div>
        <div class="text-[11px] font-medium tracking-[0.02em] text-muted">Local API Manager</div>
      </div>
    </div>

    <nav class="flex-1 space-y-5 overflow-y-auto px-3 py-4">
      {#each tabs as group (group.section)}
        <div>
          <div class="px-3 pb-2 text-[10px] font-semibold uppercase tracking-[0.16em] text-muted/80">{group.section}</div>
          <div class="space-y-0.5">
            {#each group.items as item (item.id)}
              {@const Icon = item.icon}
              <button
                class="group relative flex w-full items-center gap-2.5 rounded-xl px-3 py-2 text-left text-[13px] font-medium transition
                  {tab === item.id
                    ? 'bg-accentsoft text-accent'
                    : 'text-ink2 hover:bg-surface2 hover:text-ink'}"
                onclick={() => (tab = item.id as Tab)}
              >
                {#if tab === item.id}
                  <span class="absolute left-0 top-1/2 h-4 w-[3px] -translate-y-1/2 rounded-r-full bg-accent"></span>
                {/if}
                <Icon size={17} strokeWidth={2} class={tab === item.id ? "text-accent" : "text-muted group-hover:text-ink"} />
                {item.label}
              </button>
            {/each}
          </div>
        </div>
      {/each}
    </nav>

    <div class="space-y-3 border-t border-line p-3">
      <div class="rounded-xl border border-line bg-surface2/60 px-3 py-2.5">
        <div class="flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-[0.12em] text-muted">
          <Zap size={11} class={online ? "text-ok" : "text-muted"} />
          Local endpoint
        </div>
        <div class="mt-1 truncate font-mono text-[11px] text-ink2" title={endpoint}>{endpoint.replace("http://", "")}</div>
        <div class="mt-1.5 flex items-center gap-1.5 text-[11px] text-muted">
          <span class="inline-block h-1.5 w-1.5 rounded-full {online ? 'bg-ok' : 'bg-muted'}"></span>
          {online ? "Listening on 127.0.0.1" : "Connecting…"}
        </div>
      </div>
      <button class="btn-secondary w-full !justify-start" onclick={() => applyTheme(!dark)}>
        {#if dark}
          <Sun size={16} class="text-muted" /> Light mode
        {:else}
          <Moon size={16} class="text-muted" /> Dark mode
        {/if}
      </button>
    </div>
  </aside>

  <main class="relative min-w-0 flex-1 overflow-y-auto">
    <!-- Top bar -->
    <div class="sticky top-0 z-20 flex items-center justify-between border-b border-line bg-bg/85 px-7 py-2.5 backdrop-blur">
      <div class="flex items-center gap-2 text-xs text-muted">
        <span class="inline-block h-1.5 w-1.5 rounded-full {netOnline ? 'bg-ok' : 'bg-warn'}"></span>
        {netOnline ? "Internet reachable" : "Internet offline — network waits active"}
      </div>
      <NotificationsBell />
    </div>
    <div class="mx-auto max-w-[1120px] px-7 py-7">
      {#if tab === "dashboard"}
        <Dashboard onNavigate={(t) => (tab = t as Tab)} />
      {:else if tab === "providers"}
        <Providers />
      {:else if tab === "models"}
        <Models />
      {:else if tab === "opencode"}
        <OpenCode />
      {:else if tab === "usage"}
        <Usage />
      {:else if tab === "logs"}
        <Logs />
      {:else if tab === "settings"}
        <Settings />
      {/if}
    </div>
  </main>
</div>

<ToastHost />
