<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import * as AppService from "../../../bindings/keyroute/appservice";
  import type { SyncStatus, SessionMember } from "../../../bindings/keyroute/internal/sync/models";
  import {
    Cloud, CloudOff, RefreshCw, Link2, LogOut, Users, Copy, Check, Code2,
    ShieldCheck, Laptop, Plus, DoorOpen, CircleDot, TriangleAlert, Save,
  } from "lucide-svelte";
  import { errorMessage, formatCompact, formatCost, formatDate, formatNumber } from "../format";
  import { toasts } from "../toast.svelte";

  let { bare = false }: { bare?: boolean } = $props();

  let status = $state<SyncStatus | null>(null);
  let loading = $state(true);
  let busy = $state(false);
  let syncing = $state(false);
  let showSetup = $state(false);
  let setupSql = $state("");
  let sqlCopied = $state(false);

  // Connection form
  let url = $state("");
  let anonKey = $state("");
  let email = $state("");
  let password = $state("");
  let passphrase = $state("");
  let passphraseConfirm = $state("");

  // Device + session forms
  let deviceName = $state("");
  let sessionName = $state("");
  let sessionLimit = $state(2);
  let joinCode = $state("");
  let members = $state<SessionMember[]>([]);

  let pollTimer: ReturnType<typeof setInterval> | undefined;

  async function load() {
    try {
      status = await AppService.GetSyncStatus();
      deviceName = status.deviceName || "";
      if (status.session) {
        try {
          members = (await AppService.GetSyncSessionMembers()) ?? [];
        } catch {
          members = [];
        }
      } else {
        members = [];
      }
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      loading = false;
    }
  }

  async function loadSetupSql() {
    if (setupSql) return;
    try {
      setupSql = await AppService.GetSyncSetupSQL();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  }

  async function toggleSetup() {
    showSetup = !showSetup;
    if (showSetup) await loadSetupSql();
  }

  async function copySetupSql() {
    await loadSetupSql();
    try {
      await navigator.clipboard.writeText(setupSql);
      sqlCopied = true;
      setTimeout(() => (sqlCopied = false), 1800);
    } catch {
      toasts.error("Clipboard is unavailable in this webview.");
    }
  }

  onMount(() => {
    load();
    pollTimer = setInterval(async () => {
      if (busy) return;
      try {
        const next = await AppService.GetSyncStatus();
        status = next;
        if (next.session && !busy) {
          try {
            members = (await AppService.GetSyncSessionMembers()) ?? [];
          } catch {
            // keep previous member list on transient errors
          }
        }
      } catch {
        // background polling should not raise toasts
      }
    }, 6000);
  });

  onDestroy(() => {
    if (pollTimer) clearInterval(pollTimer);
  });

  async function connect() {
    if (!url.trim() || !anonKey.trim() || !email.trim() || !password) {
      toasts.error("Fill in the Supabase URL, anon key, email and password.");
      return;
    }
    if (passphrase.length < 8) {
      toasts.error("Use a sync passphrase of at least 8 characters.");
      return;
    }
    if (passphrase !== passphraseConfirm) {
      toasts.error("The sync passphrases do not match.");
      return;
    }
    busy = true;
    try {
      status = await AppService.ConnectSync({
        url: url.trim(),
        anonKey: anonKey.trim(),
        email: email.trim(),
        password,
        passphrase,
      });
      password = "";
      passphrase = "";
      passphraseConfirm = "";
      toasts.success("Connected. KeyRoute is now syncing automatically.");
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  async function syncNow() {
    syncing = true;
    try {
      const result = await AppService.SyncNow();
      toasts.success(`Synced — pulled ${result.pulled}, applied ${result.applied}, pushed ${result.pushed}.`);
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
      await load();
    } finally {
      syncing = false;
    }
  }

  async function disconnect() {
    busy = true;
    try {
      await AppService.DisconnectSync();
      toasts.success("Supabase sync disconnected.");
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  async function saveDeviceName() {
    if (!deviceName.trim()) {
      toasts.error("Device name cannot be empty.");
      return;
    }
    busy = true;
    try {
      status = await AppService.SetSyncDeviceName(deviceName.trim());
      toasts.success("PC name updated.");
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  async function createSession() {
    if (sessionLimit < 1 || sessionLimit > 16) {
      toasts.error("PC limit must be between 1 and 16.");
      return;
    }
    busy = true;
    try {
      await AppService.CreateSyncSession(sessionName.trim() || "Sync session", sessionLimit);
      toasts.success("Session created and this PC joined.");
      sessionName = "";
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  async function joinSession() {
    if (!joinCode.trim()) {
      toasts.error("Enter a session code.");
      return;
    }
    busy = true;
    try {
      await AppService.JoinSyncSession(joinCode.trim());
      toasts.success("Joined sync session.");
      joinCode = "";
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
      await load();
    } finally {
      busy = false;
    }
  }

  async function leaveSession() {
    busy = true;
    try {
      await AppService.LeaveSyncSession();
      toasts.success("Left the session.");
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  async function closeSession() {
    busy = true;
    try {
      await AppService.CloseSyncSession();
      toasts.success("Session closed. All PCs' totals stay merged in lifetime usage.");
      await load();
    } catch (e) {
      toasts.error(errorMessage(e));
    } finally {
      busy = false;
    }
  }

  async function copyCode(code: string) {
    try {
      await navigator.clipboard.writeText(code);
      toasts.success("Session code copied.");
    } catch {
      toasts.error("Clipboard is unavailable in this webview.");
    }
  }

  let sessionUsage = $derived(status?.sessionUsage ?? []);
  let lifetimeByDevice = $derived(status?.lifetimeByDevice ?? []);
</script>

<section class="card p-6">
  {#if bare}
    <div class="flex flex-wrap items-center justify-end gap-2">
      <button class="btn-secondary !h-9 text-xs" onclick={toggleSetup}>
        <Code2 size={14} /> {showSetup ? "Hide setup SQL" : "Supabase setup SQL"}
      </button>
      {#if status?.configured}
        <span class="chip-ok"><CircleDot size={11} /> connected</span>
      {:else}
        <span class="chip-neutral">not connected</span>
      {/if}
    </div>
  {:else}
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl {status?.configured ? 'bg-oksoft text-ok' : 'bg-accentsoft text-accent'}">
          {#if status?.configured}<Cloud size={17} />{:else}<CloudOff size={17} />{/if}
        </div>
        <div>
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Supabase cloud sync</h2>
          <p class="mt-0.5 max-w-2xl text-xs leading-relaxed text-muted">
            Sync providers, API keys, models, projects, settings, notifications and token usage across your PCs.
            API keys are encrypted with your sync passphrase before upload; only ciphertext reaches Supabase.
          </p>
        </div>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button class="btn-secondary !h-9 text-xs" onclick={toggleSetup}>
          <Code2 size={14} /> {showSetup ? "Hide setup SQL" : "Supabase setup SQL"}
        </button>
        {#if status?.configured}
          <span class="chip-ok"><CircleDot size={11} /> connected</span>
        {:else}
          <span class="chip-neutral">not connected</span>
        {/if}
      </div>
    </div>
  {/if}

  {#if showSetup}
    <div class="mt-4 rounded-xl border border-line bg-surface2/50 p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="text-xs font-medium text-ink2">Run once in Supabase → SQL Editor, then reload the API schema.</div>
        <button class="btn-secondary !h-8 text-xs" onclick={copySetupSql}>
          {#if sqlCopied}<Check size={13} class="text-ok" /> Copied{:else}<Copy size={13} /> Copy SQL{/if}
        </button>
      </div>
      <pre class="mt-3 max-h-72 overflow-auto rounded-lg border border-line bg-surface p-3 font-mono text-[11px] leading-relaxed text-ink2">{setupSql || "Loading SQL…"}</pre>
      <p class="mt-2 text-[11px] leading-relaxed text-muted">
        In Supabase Auth, enable Email provider and create/confirm your user account. Use the same email and sync passphrase on every PC.
      </p>
    </div>
  {/if}

  {#if loading && !status}
    <div class="mt-4 text-xs text-muted">Loading sync status…</div>
  {:else if status && !status.configured}
    <div class="mt-5 grid gap-4 lg:grid-cols-2">
      <div class="space-y-3">
        <div>
          <label class="label" for="sync-url">Supabase project URL</label>
          <input id="sync-url" class="input" placeholder="https://your-project.supabase.co" bind:value={url} />
        </div>
        <div>
          <label class="label" for="sync-anon">Supabase anon / publishable key</label>
          <input id="sync-anon" class="input font-mono text-xs" placeholder="eyJhbGciOi…" bind:value={anonKey} />
        </div>
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label class="label" for="sync-email">Account email</label>
            <input id="sync-email" class="input" type="email" autocomplete="username" bind:value={email} />
          </div>
          <div>
            <label class="label" for="sync-password">Account password</label>
            <input id="sync-password" class="input" type="password" autocomplete="current-password" bind:value={password} />
          </div>
        </div>
      </div>
      <div class="space-y-3">
        <div>
          <label class="label" for="sync-pass">Sync passphrase (encrypts API keys)</label>
          <input id="sync-pass" class="input" type="password" autocomplete="new-password" placeholder="At least 8 characters" bind:value={passphrase} />
        </div>
        <div>
          <label class="label" for="sync-pass2">Confirm sync passphrase</label>
          <input id="sync-pass2" class="input" type="password" autocomplete="new-password" bind:value={passphraseConfirm} />
        </div>
        <div class="rounded-xl border border-line bg-surface2/50 p-3 text-[11px] leading-relaxed text-muted">
          <div class="flex items-center gap-1.5 font-semibold uppercase tracking-[0.1em] text-ink2"><ShieldCheck size={12} /> Keep this passphrase safe</div>
          <p class="mt-1.5">
            The passphrase never leaves this PC. It is stored in the OS keychain (or fallback secrets file) so auto-sync works on launch.
            Other PCs must enter the same passphrase for this account.
          </p>
        </div>
        <button class="btn-primary w-full" onclick={connect} disabled={busy}>
          {#if busy}<RefreshCw size={15} class="animate-spin" /> Connecting…{:else}<Link2 size={15} /> Connect &amp; start syncing{/if}
        </button>
      </div>
    </div>
  {:else if status}
    <!-- Connected -->
    <div class="mt-5 space-y-5">
      <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
          <div class="eyebrow">Account</div>
          <div class="mt-1 truncate text-[13px] font-medium text-ink2">{status.email || "—"}</div>
          <div class="mt-0.5 truncate font-mono text-[11px] text-muted" title={status.url}>{status.url.replace(/^https?:\/\//, "")}</div>
        </div>
        <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
          <div class="eyebrow">Last sync</div>
          <div class="mt-1 text-[13px] font-medium text-ink2">{status.lastSyncAt ? formatDate(status.lastSyncAt) : "Not yet"}</div>
          <div class="mt-0.5 text-[11px] text-muted">{status.syncing ? "Syncing…" : "Auto-sync active"}</div>
        </div>
        <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
          <div class="eyebrow">Pending changes</div>
          <div class="num mt-1 text-[13px] font-medium text-ink2">{formatNumber(status.pendingChanges)}</div>
          <div class="mt-0.5 text-[11px] text-muted">local changes waiting to upload</div>
        </div>
        <div class="rounded-xl border border-line bg-surface2/40 p-3.5">
          <div class="eyebrow">This PC</div>
          <div class="mt-1 truncate text-[13px] font-medium text-ink2">{status.deviceName}</div>
          <div class="mt-0.5 truncate font-mono text-[10px] text-muted" title={status.deviceId}>{status.deviceId || "—"}</div>
        </div>
      </div>

      {#if status.lastError}
        <div class="flex items-start gap-2 rounded-xl border border-bad/25 bg-badsoft px-3.5 py-2.5 text-xs text-bad">
          <TriangleAlert size={14} class="mt-0.5 shrink-0" />
          <div>
            <div class="font-semibold">Last sync failed</div>
            <div class="mt-0.5 break-words">{status.lastError}</div>
          </div>
        </div>
      {/if}

      <div class="flex flex-wrap items-end gap-3">
        <button class="btn-primary !h-9" onclick={syncNow} disabled={syncing || busy || status.syncing}>
          <RefreshCw size={14} class={syncing || status.syncing ? "animate-spin" : ""} />
          {syncing || status.syncing ? "Syncing…" : "Sync now"}
        </button>
        <div class="flex items-end gap-2">
          <div>
            <label class="label" for="sync-device-name">PC name</label>
            <input id="sync-device-name" class="input !h-9 !w-44 text-xs" bind:value={deviceName} />
          </div>
          <button class="btn-secondary !h-9" onclick={saveDeviceName} disabled={busy || deviceName.trim() === (status.deviceName || "")}>
            <Save size={14} /> Save
          </button>
        </div>
        <button class="btn-secondary !h-9 ml-auto text-bad" onclick={disconnect} disabled={busy || syncing}>
          <LogOut size={14} /> Disconnect this PC
        </button>
      </div>

      <!-- Session room -->
      <div class="rounded-xl border border-line p-4">
        <div class="flex items-center gap-2">
          <Users size={15} class="text-muted" />
          <h3 class="text-[13px] font-semibold">Sync sessions</h3>
        </div>

        {#if status.session}
          {@const sess = status.session}
          <div class="mt-3 grid gap-3 lg:grid-cols-2">
            <div class="rounded-lg border border-line bg-surface2/40 p-3.5">
              <div class="flex items-center justify-between gap-2">
                <div class="text-[13px] font-semibold">{sess.name}</div>
                <span class="chip-ok"><CircleDot size={11} /> active</span>
              </div>
              <div class="mt-2 flex flex-wrap items-center gap-2 text-xs text-muted">
                <span>Code</span>
                <code class="rounded-md border border-line bg-surface px-2 py-1 font-mono text-[13px] font-semibold tracking-[0.12em] text-ink">{sess.code}</code>
                <button class="btn-secondary !h-7 !px-2 text-[11px]" onclick={() => copyCode(sess.code)}><Copy size={12} /> Copy</button>
              </div>
              <div class="mt-2 text-[11px] text-muted">
                PC limit <span class="num font-medium text-ink2">{sess.maxDevices}</span>
                {#if members.length > 0} · {members.filter((m) => m.active).length} active{/if}
              </div>
              {#if members.length > 0}
                <div class="mt-2.5 space-y-1">
                  {#each members as m (m.deviceId)}
                    <div class="flex items-center gap-2 text-[11px]">
                      <Laptop size={12} class={m.active ? "text-ok" : "text-muted"} />
                      <span class="truncate text-ink2">{m.deviceName || m.deviceId}</span>
                      {#if m.isThisPc}<span class="chip-neutral !py-0 !text-[10px]">this PC</span>{/if}
                      <span class="ml-auto text-muted">{m.active ? "active" : "left"}</span>
                    </div>
                  {/each}
                </div>
              {/if}
              <div class="mt-3 flex flex-wrap gap-2">
                <button class="btn-secondary !h-8 text-xs" onclick={leaveSession} disabled={busy}>
                  <DoorOpen size={13} /> Leave session
                </button>
                <button class="btn-secondary !h-8 text-xs text-bad" onclick={closeSession} disabled={busy}>
                  Close for all PCs
                </button>
              </div>
            </div>

            <div class="rounded-lg border border-line bg-surface2/40 p-3.5">
              <div class="text-[12px] font-semibold text-ink2">Session tokens by PC</div>
              <div class="mt-2 overflow-x-auto">
                <table class="w-full text-left text-[11px]">
                  <thead class="text-muted">
                    <tr>
                      <th class="pb-1.5 font-medium">PC</th>
                      <th class="pb-1.5 text-right font-medium">Requests</th>
                      <th class="pb-1.5 text-right font-medium">Tokens</th>
                      <th class="pb-1.5 text-right font-medium">Cost</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each sessionUsage as row (row.deviceId)}
                      <tr class="border-t border-line/70">
                        <td class="py-1.5 pr-2 text-ink2">{row.deviceName || row.deviceId || "Unknown"}</td>
                        <td class="num py-1.5 text-right text-ink2">{formatNumber(row.requests)}</td>
                        <td class="num py-1.5 text-right font-medium text-ink">{formatCompact(row.totalTokens)}</td>
                        <td class="num py-1.5 text-right text-ink2">{formatCost(row.costEstimate)}</td>
                      </tr>
                    {:else}
                      <tr><td colspan="4" class="py-3 text-center text-muted">No token usage in this session yet.</td></tr>
                    {/each}
                  </tbody>
                  {#if sessionUsage.length > 0}
                    <tfoot>
                      <tr class="border-t border-line font-semibold">
                        <td class="pt-1.5 text-ink2">Combined</td>
                        <td class="num pt-1.5 text-right text-ink2">{formatNumber(sessionUsage.reduce((a, r) => a + r.requests, 0))}</td>
                        <td class="num pt-1.5 text-right text-ink">{formatCompact(sessionUsage.reduce((a, r) => a + r.totalTokens, 0))}</td>
                        <td class="num pt-1.5 text-right text-ink2">{formatCost(sessionUsage.reduce((a, r) => a + r.costEstimate, 0))}</td>
                      </tr>
                    </tfoot>
                  {/if}
                </table>
              </div>
              <p class="mt-2 text-[11px] leading-relaxed text-muted">
                Usage is merged by globally unique event IDs, so duplicate syncs never double-count. Closing a session keeps all merged tokens in lifetime totals.
              </p>
            </div>
          </div>
        {:else}
          <div class="mt-3 grid gap-3 lg:grid-cols-2">
            <div class="rounded-lg border border-line bg-surface2/40 p-3.5">
              <div class="text-[12px] font-semibold text-ink2">Create a session (PC 1)</div>
              <p class="mt-1 text-[11px] leading-relaxed text-muted">Start a named room and choose how many PCs may join. Example: 1 PC for a solo session, 2 PCs for a paired session.</p>
              <div class="mt-3 flex flex-wrap items-end gap-2">
                <div class="min-w-[150px] flex-1">
                  <label class="label" for="session-name">Session name</label>
                  <input id="session-name" class="input !h-9 text-xs" placeholder="Office + laptop" bind:value={sessionName} />
                </div>
                <div>
                  <label class="label" for="session-limit">PC limit</label>
                  <input id="session-limit" class="input num !h-9 !w-20" type="number" min="1" max="16" bind:value={sessionLimit} />
                </div>
                <button class="btn-primary !h-9" onclick={createSession} disabled={busy}>
                  <Plus size={14} /> Create
                </button>
              </div>
            </div>
            <div class="rounded-lg border border-line bg-surface2/40 p-3.5">
              <div class="text-[12px] font-semibold text-ink2">Join a session (PC 2)</div>
              <p class="mt-1 text-[11px] leading-relaxed text-muted">Enter the code shown on the first PC. Supabase enforces the PC limit atomically when joining.</p>
              <div class="mt-3 flex flex-wrap items-end gap-2">
                <div class="min-w-[180px] flex-1">
                  <label class="label" for="join-code">Session code</label>
                  <input id="join-code" class="input !h-9 font-mono text-xs uppercase tracking-[0.12em]" placeholder="ABCD2345" bind:value={joinCode} />
                </div>
                <button class="btn-secondary !h-9" onclick={joinSession} disabled={busy}>
                  <Link2 size={14} /> Join
                </button>
              </div>
            </div>
          </div>
        {/if}
      </div>

      {#if lifetimeByDevice.length > 0}
        <div class="rounded-xl border border-line p-4">
          <div class="flex items-center gap-2">
            <Laptop size={15} class="text-muted" />
            <h3 class="text-[13px] font-semibold">Lifetime tokens by PC</h3>
            <span class="ml-auto text-[11px] text-muted">all synced PCs combined in main totals</span>
          </div>
          <div class="mt-2 overflow-x-auto">
            <table class="w-full text-left text-[12px]">
              <thead class="text-[11px] text-muted">
                <tr>
                  <th class="pb-1.5 font-medium">PC</th>
                  <th class="pb-1.5 text-right font-medium">Requests</th>
                  <th class="pb-1.5 text-right font-medium">Prompt</th>
                  <th class="pb-1.5 text-right font-medium">Completion</th>
                  <th class="pb-1.5 text-right font-medium">Total tokens</th>
                  <th class="pb-1.5 text-right font-medium">Cost</th>
                </tr>
              </thead>
              <tbody>
                {#each lifetimeByDevice as row (row.deviceId)}
                  <tr class="border-t border-line/70">
                    <td class="py-1.5 pr-2 text-ink2">{row.deviceName || row.deviceId || "Unknown"}</td>
                    <td class="num py-1.5 text-right text-ink2">{formatNumber(row.requests)}</td>
                    <td class="num py-1.5 text-right text-ink2">{formatCompact(row.promptTokens)}</td>
                    <td class="num py-1.5 text-right text-ink2">{formatCompact(row.completionTokens)}</td>
                    <td class="num py-1.5 text-right font-medium text-ink">{formatCompact(row.totalTokens)}</td>
                    <td class="num py-1.5 text-right text-ink2">{formatCost(row.costEstimate)}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        </div>
      {/if}
    </div>
  {/if}
</section>
