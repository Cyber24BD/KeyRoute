<script lang="ts">
  import { onMount, onDestroy } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { Notification } from "../../../bindings/keyroute/internal/store/models";
  import {
    Bell, Wallet, ShieldAlert, Clock, WifiOff, Gauge, CircleAlert, Check, Trash2, CheckCheck, BellOff,
  } from "lucide-svelte";
  import { formatDate, errorMessage } from "../format";
  import { toasts } from "../toast.svelte";

  let open = $state(false);
  let items = $state<Notification[]>([]);
  let unread = $state(0);
  let timer: ReturnType<typeof setInterval> | undefined;

  async function refresh() {
    try {
      const [list, count] = await Promise.all([
        AppService.ListNotifications(50),
        AppService.UnreadNotificationCount(),
      ]);
      items = list ?? [];
      unread = count ?? 0;
    } catch {
      // silent: notifications are non-critical
    }
  }

  function toggle() {
    open = !open;
    if (open) refresh();
  }

  async function markRead(n: Notification) {
    if (n.read) return;
    try {
      await AppService.MarkNotificationRead(n.id);
      n.read = true;
      unread = Math.max(0, unread - 1);
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function markAll() {
    try {
      await AppService.MarkAllNotificationsRead();
      await refresh();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function remove(n: Notification) {
    try {
      await AppService.DeleteNotification(n.id);
      await refresh();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function clearAll() {
    try {
      await AppService.ClearNotifications();
      await refresh();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  function iconFor(kind: string) {
    switch (kind) {
      case "quota": return Wallet;
      case "auto_disable": return ShieldAlert;
      case "auth": return ShieldAlert;
      case "slow": return Clock;
      case "network": return WifiOff;
      case "rate_limit": return Gauge;
      default: return CircleAlert;
    }
  }

  function toneFor(severity: string, kind: string) {
    if (severity === "error") return "bg-badsoft text-bad";
    if (kind === "slow" || kind === "network" || kind === "rate_limit") return "bg-warnsoft text-warn";
    return "bg-infosoft text-info";
  }

  onMount(() => {
    refresh();
    timer = setInterval(refresh, 10000);
  });

  onDestroy(() => {
    if (timer) clearInterval(timer);
  });
</script>

<div class="relative">
  <button class="btn-secondary relative !h-9 !w-9 !px-0" onclick={toggle} aria-label="Notifications" title="Notifications">
    <Bell size={16} />
    {#if unread > 0}
      <span class="absolute -right-1 -top-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-bad px-1 text-[10px] font-semibold text-white">
        {unread > 99 ? "99+" : unread}
      </span>
    {/if}
  </button>

  {#if open}
    <button class="fixed inset-0 z-30 cursor-default" tabindex="-1" aria-label="Close notifications" onclick={() => (open = false)}></button>
    <div class="absolute right-0 top-11 z-40 w-[380px] max-w-[calc(100vw-2rem)] overflow-hidden rounded-[10px] border border-line bg-surface shadow-pop">
      <div class="flex items-center justify-between border-b border-line px-4 py-3">
        <div class="text-sm font-semibold">Notifications</div>
        <div class="flex items-center gap-1">
          <button class="btn-ghost" onclick={markAll} disabled={unread === 0} title="Mark all as read">
            <CheckCheck size={14} /> Read all
          </button>
          <button class="btn-ghost" onclick={clearAll} disabled={items.length === 0} title="Clear all">
            <Trash2 size={14} />
          </button>
        </div>
      </div>
      <div class="max-h-[420px] overflow-y-auto">
        {#if items.length === 0}
          <div class="flex flex-col items-center gap-2 px-4 py-10 text-center">
            <BellOff size={20} class="text-muted" />
            <div class="text-sm text-muted">No notifications yet.</div>
            <p class="max-w-[260px] text-xs text-muted">Quota exhaustion, auth failures, slow models and network drops will show up here.</p>
          </div>
        {:else}
          {#each items as n (n.id)}
            {@const Icon = iconFor(n.kind)}
            <div class="flex items-start gap-3 border-b border-line/70 px-4 py-3 last:border-0 {n.read ? 'opacity-60' : ''}">
              <div class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] {toneFor(n.severity, n.kind)}">
                <Icon size={15} />
              </div>
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2">
                  <div class="truncate text-[13px] font-semibold">{n.title}</div>
                  {#if !n.read}<span class="h-1.5 w-1.5 shrink-0 rounded-full bg-accent"></span>{/if}
                </div>
                <div class="mt-0.5 break-words text-xs leading-relaxed text-ink2">{n.message}</div>
                <div class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-muted">
                  {#if n.providerName}<span>{n.providerName}</span>{/if}
                  {#if n.modelName}<span class="font-mono">{n.modelName}</span>{/if}
                  <span>{formatDate(n.createdAt)}</span>
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-0.5">
                {#if !n.read}
                  <button class="btn-ghost !h-7 !w-7 !px-0" onclick={() => markRead(n)} title="Mark as read" aria-label="Mark as read">
                    <Check size={14} />
                  </button>
                {/if}
                <button class="btn-ghost !h-7 !w-7 !px-0" onclick={() => remove(n)} title="Delete" aria-label="Delete notification">
                  <Trash2 size={14} />
                </button>
              </div>
            </div>
          {/each}
        {/if}
      </div>
    </div>
  {/if}
</div>
