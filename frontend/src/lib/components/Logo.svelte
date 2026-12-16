<script lang="ts">
  let { size = 36 }: { size?: number } = $props();
</script>

<svg width={size} height={size} viewBox="0 0 40 40" fill="none" aria-hidden="true">
  <rect x="1" y="1" width="38" height="38" rx="11" fill="var(--ink)" />
  <path d="M21.5 9.5 13 20.5h6.2L17.5 30.5 27 19.2h-6.3l.8-9.7Z" fill="var(--accent)" />
  <circle cx="31" cy="9" r="2.6" fill="var(--bg)" stroke="var(--ink)" stroke-width="1.4" />
</svg>
