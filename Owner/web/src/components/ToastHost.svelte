<script lang="ts">
  import { dismissToast, ui } from '../lib/ui.svelte';
</script>

{#if ui.toasts.length > 0}
  <div class="toast-host" aria-live="polite">
    {#each ui.toasts as t (t.id)}
      <div class="toast toast-{t.kind}">
        <span>{t.message}</span>
        <button class="toast-close" onclick={() => dismissToast(t.id)} aria-label="Tutup">×</button>
      </div>
    {/each}
  </div>
{/if}
