<script lang="ts">
  import { onMount } from "svelte";
  import ToastHost from "./lib/components/ToastHost.svelte";
  import Dashboard from "./lib/screens/Dashboard.svelte";
  import Providers from "./lib/screens/Providers.svelte";
  import Models from "./lib/screens/Models.svelte";
  import Usage from "./lib/screens/Usage.svelte";
  import Logs from "./lib/screens/Logs.svelte";
  import Settings from "./lib/screens/Settings.svelte";

  type Tab = "dashboard" | "providers" | "models" | "usage" | "logs" | "settings";

  const tabs: { id: Tab; label: string; icon: string }[] = [
    { id: "dashboard", label: "Dashboard", icon: "◎" },
    { id: "providers", label: "Providers", icon: "⚿" },
    { id: "models", label: "Models & Auto", icon: "⇅" },
    { id: "usage", label: "Usage & Value", icon: "▤" },
    { id: "logs", label: "Logs", icon: "≡" },
    { id: "settings", label: "Settings", icon: "⚙" },
  ];

  let tab = $state<Tab>("dashboard");
  let dark = $state(false);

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
    applyTheme(stored ? stored === "dark" : false);
  });
</script>

<div class="flex h-full min-h-screen">
  <aside class="flex w-60 shrink-0 flex-col border-r border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900">
    <div class="flex items-center gap-2.5 px-5 py-5">
      <div class="flex h-9 w-9 items-center justify-center rounded-lg bg-indigo-600 text-sm font-bold text-white">KR</div>
      <div>
        <div class="text-sm font-bold tracking-tight">KeyRoute</div>
        <div class="text-[11px] text-slate-500 dark:text-slate-400">Local API Manager</div>
      </div>
    </div>
    <nav class="flex-1 space-y-1 px-3 py-2">
      {#each tabs as t (t.id)}
        <button
          class="flex w-full items-center gap-3 rounded-lg px-3 py-2 text-left text-sm font-medium transition
            {tab === t.id
              ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300'
              : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800'}"
          onclick={() => (tab = t.id)}
        >
          <span class="w-5 text-center text-base">{t.icon}</span>
          {t.label}
        </button>
      {/each}
    </nav>
    <div class="border-t border-slate-200 p-3 dark:border-slate-800">
      <button class="btn-secondary w-full" onclick={() => applyTheme(!dark)}>
        {dark ? "☀ Light mode" : "☾ Dark mode"}
      </button>
    </div>
  </aside>

  <main class="min-w-0 flex-1 overflow-y-auto">
    <div class="mx-auto max-w-6xl px-6 py-6">
      {#if tab === "dashboard"}
        <Dashboard onNavigate={(t) => (tab = t as Tab)} />
      {:else if tab === "providers"}
        <Providers />
      {:else if tab === "models"}
        <Models />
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
