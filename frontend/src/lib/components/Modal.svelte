<script lang="ts">
  import type { Snippet } from "svelte";
  import { X } from "lucide-svelte";

  let {
    title,
    subtitle = "",
    onclose,
    wide = false,
    children,
    footer,
  }: {
    title: string;
    subtitle?: string;
    onclose: () => void;
    wide?: boolean;
    children: Snippet;
    footer?: Snippet;
  } = $props();

  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Escape") onclose();
  }
</script>

<svelte:window {onkeydown} />

<div class="modal-backdrop" role="presentation">
  <button class="absolute inset-0 h-full w-full cursor-default" tabindex="-1" aria-label="Close dialog" onclick={onclose}></button>
  <div class="modal-panel relative max-h-[90vh] overflow-y-auto {wide ? 'max-w-2xl' : 'max-w-lg'}" role="dialog" aria-modal="true" aria-label={title}>
    <div class="flex items-start justify-between gap-4">
      <div>
        <h2 class="text-[17px] font-semibold tracking-[-0.01em] text-ink">{title}</h2>
        {#if subtitle}<p class="mt-1 text-[13px] leading-relaxed text-muted">{subtitle}</p>{/if}
      </div>
      <button class="btn-ghost -mr-1.5 -mt-1.5 !h-8 !w-8 !px-0" onclick={onclose} aria-label="Close dialog">
        <X size={17} />
      </button>
    </div>
    <div class="mt-5">{@render children()}</div>
    {#if footer}
      <div class="mt-6 flex items-center justify-between gap-2 border-t border-line pt-4">{@render footer()}</div>
    {/if}
  </div>
</div>
