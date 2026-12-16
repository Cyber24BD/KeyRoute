<script lang="ts">
  import { toasts } from "../toast.svelte";
  import { CircleCheck, CircleAlert, Info, X } from "lucide-svelte";
</script>

<div class="pointer-events-none fixed bottom-5 right-5 z-50 flex w-96 max-w-[calc(100vw-2.5rem)] flex-col gap-2">
  {#each toasts.items as t (t.id)}
    <div
      class="pointer-events-auto flex items-start gap-2.5 rounded-xl border px-3.5 py-3 text-[13px] shadow-pop
        {t.kind === 'success' ? 'border-ok/25 bg-surface text-ink' : ''}
        {t.kind === 'error' ? 'border-bad/30 bg-surface text-ink' : ''}
        {t.kind === 'info' ? 'border-line bg-surface text-ink' : ''}"
      role="status"
    >
      {#if t.kind === "success"}
        <CircleCheck size={17} class="mt-0.5 shrink-0 text-ok" />
      {:else if t.kind === "error"}
        <CircleAlert size={17} class="mt-0.5 shrink-0 text-bad" />
      {:else}
        <Info size={17} class="mt-0.5 shrink-0 text-info" />
      {/if}
      <span class="flex-1 break-words leading-snug">{t.message}</span>
      <button class="shrink-0 rounded p-0.5 text-muted transition hover:text-ink" onclick={() => toasts.dismiss(t.id)} aria-label="Dismiss">
        <X size={15} />
      </button>
    </div>
  {/each}
</div>
