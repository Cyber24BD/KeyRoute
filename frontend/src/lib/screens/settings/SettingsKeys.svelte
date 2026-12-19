<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../../bindings/keyroute/appservice";
  import type { Status } from "../../../../bindings/keyroute/models";
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import { errorMessage } from "../../format";
  import { toasts } from "../../toast.svelte";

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
  title="API key storage"
  subtitle="Provider keys are kept out of the database and never written to logs."
  {onBack}
/>

{#if status}
  <section class="card p-6">
    <div
      class="rounded-xl border px-3.5 py-3 text-[13px]
        {status.usingFallbackSecrets ? 'border-warn/25 bg-warnsoft text-warn' : 'border-ok/25 bg-oksoft text-ok'}"
    >
      {status.usingFallbackSecrets
        ? "OS keychain unavailable — using a local fallback file in the data directory."
        : "Stored in the OS keychain when available; falls back to a local file otherwise."}
    </div>
  </section>
{:else}
  <section class="card p-6">
    <div class="h-20 animate-pulse rounded-xl bg-surface2"></div>
  </section>
{/if}
