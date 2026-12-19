<script lang="ts">
  import PageHeader from "../../components/PageHeader.svelte";
  import { ArrowLeft } from "lucide-svelte";

  let {
    title,
    subtitle = "",
    onBack,
  }: {
    title: string;
    subtitle?: string;
    onBack: () => void;
  } = $props();
</script>

<PageHeader eyebrow="Settings" {title} {subtitle}>
  {#snippet actions()}
    <button class="btn-secondary" onclick={onBack}>
      <ArrowLeft size={15} /> Back to settings
    </button>
  {/snippet}
</PageHeader>
