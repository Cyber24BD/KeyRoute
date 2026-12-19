<script lang="ts">
  import SettingsPageHeader from "./SettingsPageHeader.svelte";
  import BackupRestore from "../../components/BackupRestore.svelte";

  let { onBack }: { onBack: () => void } = $props();
</script>

<SettingsPageHeader
  title="Backup & restore"
  subtitle="Export your setup to one encrypted file, or restore from a backup with a preview before anything is written."
  {onBack}
/>

<BackupRestore bare />
