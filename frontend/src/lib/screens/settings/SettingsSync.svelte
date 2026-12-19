<script lang="ts">
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import SyncPanel from "../../components/SyncPanel.svelte";

  let { onBack }: { onBack: () => void } = $props();
</script>

<SettingsPageHeader
  title="Cloud sync"
  subtitle="Sync providers, API keys, models, projects, settings and usage across your PCs."
  {onBack}
/>

<SyncPanel bare />
