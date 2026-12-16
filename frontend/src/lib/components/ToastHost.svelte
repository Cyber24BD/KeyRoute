<script lang="ts">
  import { toasts } from "../toast.svelte";
</script>

<div class="pointer-events-none fixed bottom-5 right-5 z-50 flex w-96 max-w-[calc(100vw-2.5rem)] flex-col gap-2">
  {#each toasts.items as t (t.id)}
    <div
      class="pointer-events-auto flex items-start gap-3 rounded-xl border px-4 py-3 text-sm shadow-lg
        {t.kind === 'success' ? 'border-emerald-200 bg-emerald-50 text-emerald-900 dark:border-emerald-900/60 dark:bg-emerald-950/90 dark:text-emerald-100' : ''}
        {t.kind === 'error' ? 'border-red-200 bg-red-50 text-red-900 dark:border-red-900/60 dark:bg-red-950/90 dark:text-red-100' : ''}
        {t.kind === 'info' ? 'border-slate-200 bg-white text-slate-800 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100' : ''}"
      role="status"
    >
      <span class="mt-0.5 shrink-0">{t.kind === "success" ? "✓" : t.kind === "error" ? "!" : "i"}</span>
      <span class="flex-1 break-words">{t.message}</span>
      <button class="shrink-0 opacity-60 hover:opacity-100" onclick={() => toasts.dismiss(t.id)} aria-label="Dismiss">✕</button>
    </div>
  {/each}
</div>
