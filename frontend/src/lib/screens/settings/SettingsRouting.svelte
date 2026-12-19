<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../../bindings/keyroute/appservice";
  import type { Status } from "../../../../bindings/keyroute/models";
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import { errorMessage } from "../../format";
  import { toasts } from "../../toast.svelte";
  import { Info, Clock, Route } from "lucide-svelte";

  let { onBack }: { onBack: () => void } = $props();

  let status = $state<Status | null>(null);

  onMount(async () => {
    try {
      status = await AppService.GetStatus();
    } catch (e) {
      toasts.error(errorMessage(e));
    }
  });
</script>

<SettingsPageHeader
  title="Routing & fallback"
  subtitle="Auto model candidates, retries and fallback behaviour."
  {onBack}
/>

{#if status}
  <div class="space-y-5">
    <section class="card p-6">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-accentsoft text-accent">
          <Route size={17} />
        </div>
        <div class="flex-1">
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Auto model</h2>
          <p class="mt-2 text-[13px] leading-relaxed text-ink2">
            Clients send <code class="rounded-md bg-surface2 px-1.5 py-0.5 font-mono text-[12px]">"model": "auto"</code>.
            KeyRoute tries enabled models in the priority order set on the Models screen, skipping models whose capabilities
            do not fit the request (for example vision for image input). On any failure before the first token it moves to
            the next candidate, and the first successful response is returned as a normal local response.
          </p>
          <div class="mt-4 flex flex-wrap gap-2">
            <span class="chip-neutral"><Info size={11} />{status.autoCandidates} enabled candidates</span>
            <span class="chip-neutral">Fallback before first byte</span>
            <span class="chip-neutral">Capability filtered</span>
            <span class="chip-neutral">Streaming supported</span>
          </div>
        </div>
      </div>
    </section>

    <section class="card p-6">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[8px] bg-warnsoft text-warn"><Clock size={17} /></div>
        <div class="flex-1">
          <h2 class="text-sm font-semibold tracking-[-0.01em]">Retry &amp; fallback behaviour</h2>
          <p class="mt-2 text-[13px] leading-relaxed text-ink2">
            Before falling back to the next model, KeyRoute keeps the request on the same model so a warm prompt cache is not thrown away:
          </p>
          <div class="mt-4 space-y-3 text-[13px]">
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Rate limit (429)</span>
              <span class="text-muted">wait</span>
              <span class="font-mono text-ink">5s → 20s → 30s → 60s → 120s</span>
              <span class="text-muted">on the same model, then next model</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Network offline</span>
              <span class="text-muted">background probe every 5s; request waits until internet returns, then retries the same model; no other model is tried</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Quota exhausted</span>
              <span class="text-muted">retry same model 3 times with 5s gap → if still failing, auto-disable the model (position kept) and fall back + notification. Check &amp; re-enable later from Models.</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Auth / bad request</span>
              <span class="text-muted">immediate fallback (no waiting) + notification</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Slow model</span>
              <span class="text-muted">no response within 5 minutes → skip straight to the next model with the same prompt + notification</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-neutral">Transient (5xx/stream)</span>
              <span class="text-muted">one 1s same-model retry, then fallback</span>
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="chip-warn">Manual retry</span>
              <span class="text-muted">toggle per provider (Provider wizard) or per model (Models → Settings): retry same model only, never fall back</span>
            </div>
          </div>
        </div>
      </div>
    </section>
  </div>
{:else}
  <section class="card p-6">
    <div class="h-40 animate-pulse rounded-xl bg-surface2"></div>
  </section>
{/if}
