<script lang="ts">
  import { tick } from "svelte";
  import SettingsOverview from "./settings/SettingsOverview.svelte";
  import SettingsEndpoint from "./settings/SettingsEndpoint.svelte";
  import SettingsStorage from "./settings/SettingsStorage.svelte";
  import SettingsKeys from "./settings/SettingsKeys.svelte";
  import SettingsRouting from "./settings/SettingsRouting.svelte";
  import SettingsSync from "./settings/SettingsSync.svelte";
  import SettingsBackup from "./settings/SettingsBackup.svelte";
  import SettingsCleanup from "./settings/SettingsCleanup.svelte";
  import type { SettingsPage } from "./settings/types";

  let page = $state<SettingsPage>("overview");

  async function go(next: SettingsPage) {
    page = next;
    await tick();
    document.querySelector("main")?.scrollTo({ top: 0 });
  }

  const back = () => void go("overview");
</script>

{#if page === "overview"}
  <SettingsOverview onOpen={(next) => void go(next)} />
{:else if page === "endpoint"}
  <SettingsEndpoint onBack={back} />
{:else if page === "storage"}
  <SettingsStorage onBack={back} />
{:else if page === "keys"}
  <SettingsKeys onBack={back} />
{:else if page === "routing"}
  <SettingsRouting onBack={back} />
{:else if page === "sync"}
  <SettingsSync onBack={back} />
{:else if page === "backup"}
  <SettingsBackup onBack={back} />
{:else if page === "cleanup"}
  <SettingsCleanup onBack={back} />
{/if}
