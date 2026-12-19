<script lang="ts">
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import CleanupPanel from "../../components/CleanupPanel.svelte";

  let { onBack }: { onBack: () => void } = $props();
</script>

<SettingsPageHeader
  title="Cleaning & reset"
  subtitle="Delete selected data sections, wipe app data, reset settings or factory-reset this PC."
  {onBack}
/>

<CleanupPanel bare />
