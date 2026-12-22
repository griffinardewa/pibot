<script lang="ts">
  import { answerConfirm, ui } from '../lib/ui.svelte';
</script>

{#if ui.confirmModal}
  <div class="modal-backdrop" role="alertdialog" aria-modal="true" aria-labelledby="confirm-title">
    <div class="modal" style="max-width: 440px;">
      <h2 id="confirm-title" style="margin: 0 0 8px; font-size: 17px;">{ui.confirmModal.title}</h2>
      <p class="muted" style="margin: 0 0 18px; font-size: 13px;">{ui.confirmModal.message}</p>
      <div class="row" style="justify-content: flex-end;">
        <button class="btn" onclick={() => answerConfirm(false)}>Batal</button>
        <button
          class="btn {ui.confirmModal.danger ? 'btn-danger' : 'btn-primary'}"
          onclick={() => answerConfirm(true)}
        >
          {ui.confirmModal.confirmLabel ?? 'Lanjutkan'}
        </button>
      </div>
    </div>
  </div>
{/if}
