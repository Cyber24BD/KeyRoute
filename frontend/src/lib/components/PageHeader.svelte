<script lang="ts">
  import type { Snippet } from "svelte";

  let {
    eyebrow,
    title,
    subtitle = "",
    actions,
  }: {
    eyebrow: string;
    title: string;
    subtitle?: string;
    actions?: Snippet;
  } = $props();
</script>

<header class="mb-7 flex flex-wrap items-end justify-between gap-4">
  <div class="min-w-0">
    <div class="eyebrow">{eyebrow}</div>
    <h1 class="page-title mt-1">{title}</h1>
    {#if subtitle}<p class="page-sub max-w-2xl">{subtitle}</p>{/if}
  </div>
  {#if actions}
    <div class="flex shrink-0 flex-wrap items-center gap-2">{@render actions()}</div>
  {/if}
</header>
