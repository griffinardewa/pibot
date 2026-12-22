<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import type { OwnerIdentity } from '../lib/types';

  let { onLogin }: { onLogin: (owner: OwnerIdentity) => void } = $props();

  let email = $state('');
  let password = $state('');
  let loading = $state(false);
  let error = $state('');

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    error = '';
    loading = true;
    try {
      const res = await api.login(email.trim(), password);
      onLogin(res.owner);
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Gagal login ke panel Owner';
    } finally {
      loading = false;
    }
  }
</script>

<div class="login-page">
  <form class="login-card" onsubmit={submit}>
    <div style="margin-bottom: 20px;">
      <div class="login-brand">
        <div class="login-logo" aria-hidden="true">
          <svg viewBox="0 0 686 529" width="26" height="20" fill="none">
            <path d="M 59,143 H 42 A 32,32 0 0 0 10,175 V 260 A 32,32 0 0 0 42,292 H 59 Z" fill="#ffffff" />
            <path d="M 627,143 H 644 A 32,32 0 0 1 676,175 V 260 A 32,32 0 0 1 644,292 H 627 Z" fill="#ffffff" />
            <rect x="80" y="10" width="526" height="415" rx="85" ry="85" fill="#ffffff" />
            <path d="M 170,415 V 519 L 286,425 Z" fill="#ffffff" />
            <rect x="189" y="155" width="66" height="109" rx="33" ry="33" fill="#0EB853" />
            <rect x="431" y="155" width="66" height="109" rx="33" ry="33" fill="#0EB853" />
            <path d="M 275,312 Q 343,360 411,312" stroke="#0EB853" stroke-width="18" stroke-linecap="round" fill="none" />
          </svg>
        </div>
        <div>
          <div class="brand-sub brand-sub-light">Pibot.id</div>
          <h1 style="margin: 1px 0 0; font-size: 20px; letter-spacing: -0.02em;">Owner Control Panel</h1>
        </div>
      </div>
      <p class="page-sub">Khusus akun dengan peran <code>owner</code>. Terisolasi dari sesi pengguna biasa.</p>
    </div>

    {#if error}
      <div class="error-box">{error}</div>
    {/if}

    <div class="field">
      <label for="owner-email">Email Owner</label>
      <input
        id="owner-email"
        class="input"
        type="email"
        bind:value={email}
        placeholder="owner@pibot.id"
        autocomplete="username"
        required
      />
    </div>

    <div class="field">
      <label for="owner-password">Password</label>
      <input
        id="owner-password"
        class="input"
        type="password"
        bind:value={password}
        placeholder="••••••••"
        autocomplete="current-password"
        required
      />
    </div>

    <button class="btn btn-primary" style="width: 100%; margin-top: 6px;" disabled={loading} type="submit">
      {loading ? 'Memverifikasi...' : 'Masuk ke Panel Owner'}
    </button>
  </form>
</div>
