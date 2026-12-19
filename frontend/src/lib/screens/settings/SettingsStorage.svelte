<script lang="ts">
  import { onMount } from "svelte";
  import * as AppService from "../../../../bindings/keyroute/appservice";
  import type { Status } from "../../../../bindings/keyroute/models";
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import { errorMessage } from "../../format";
  import { toasts } from "../../toast.svelte";
  import { FolderOpen } from "lucide-svelte";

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
  title="Storage"
  subtitle="SQLite database and local directories. Back up this folder to preserve history."
  {onBack}
/>

{#if status}
  <section class="card p-6">
    <dl class="space-y-3 text-[13px]">
      <div>
        <dt class="label !mb-1">Data directory</dt>
        <dd class="flex items-center gap-1.5 break-all font-mono text-[12px] text-ink2">
          <FolderOpen size={13} class="shrink-0 text-muted" />{status.dataDir}
        </dd>
      </div>
      <div>
        <dt class="label !mb-1">Database file</dt>
        <dd class="break-all font-mono text-[12px] text-ink2">{status.database}</dd>
      </div>
      <div>
        <dt class="label !mb-1">Schema version</dt>
        <dd class="font-mono text-[12px] text-ink2">v{status.schemaVersion}</dd>
      </div>
    </dl>
  </section>
{:else}
  <section class="card p-6">
    <div class="h-32 animate-pulse rounded-xl bg-surface2"></div>
  </section>
{/if}
