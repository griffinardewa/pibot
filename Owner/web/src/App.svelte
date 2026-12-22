<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from './lib/api';
  import { connectHealthStream, type ConnectionState, type SSEController } from './lib/sse';
  import type { OwnerIdentity, SystemSnapshot } from './lib/types';
  import LoginView from './components/LoginView.svelte';
  import OverviewView from './components/OverviewView.svelte';
  import UsersView from './components/UsersView.svelte';
  import BotsView from './components/BotsView.svelte';
  import GroupsView from './components/GroupsView.svelte';
  import AnalyticsView from './components/AnalyticsView.svelte';
  import ModerationView from './components/ModerationView.svelte';
  import LogsView from './components/LogsView.svelte';
  import ConsoleView from './components/ConsoleView.svelte';
  import PlatformView from './components/PlatformView.svelte';
  import BillingView from './components/BillingView.svelte';
  import OpsView from './components/OpsView.svelte';
  import InfraView from './components/InfraView.svelte';
  import SecurityView from './components/SecurityView.svelte';
  import SettingsView from './components/SettingsView.svelte';
  import CommandPalette from './components/CommandPalette.svelte';
  import ConfirmModal from './components/ConfirmModal.svelte';
  import ToastHost from './components/ToastHost.svelte';

  type Tab = 'overview' | 'users' | 'bots' | 'groups' | 'analytics' | 'moderation' | 'platform' | 'billing' | 'ops' | 'infra' | 'security' | 'logs' | 'console' | 'settings';

  interface NavItem {
    id: Tab;
    label: string;
    icon: string;
  }

  interface NavGroup {
    title: string;
    items: NavItem[];
  }

  const validTabs: Tab[] = ['overview', 'users', 'bots', 'groups', 'analytics', 'moderation', 'platform', 'billing', 'ops', 'infra', 'security', 'logs', 'console', 'settings'];

  const navGroups: NavGroup[] = [
    {
      title: 'Utama',
      items: [
        { id: 'overview', label: 'Ringkasan', icon: 'M3 13h8V3H3v10zm0 8h8v-6H3v6zm10 0h8V11h-8v10zm0-18v6h8V3h-8z' },
      ],
    },
    {
      title: 'Operasional',
      items: [
        { id: 'users', label: 'Users', icon: 'M16 11a4 4 0 1 0-8 0 4 4 0 0 0 8 0zm-9 8a7 7 0 0 1 10 0H7z' },
        { id: 'bots', label: 'Fleet Bot', icon: 'M12 2v4m-5 4h10a3 3 0 0 1 3 3v4a3 3 0 0 1-3 3H7a3 3 0 0 1-3-3v-4a3 3 0 0 1 3-3zm2 5h.01M15 15h.01' },
        { id: 'groups', label: 'Grup WA', icon: 'M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2m8-10a4 4 0 1 0 0-8 4 4 0 0 0 0 8zm14 10v-2a4 4 0 0 0-3-3.87m-4-12a4 4 0 0 1 0 7.75' },
        { id: 'billing', label: 'Billing', icon: 'M2 7h20v10H2V7zm0 4h20' },
        { id: 'ops', label: 'Ops & Support', icon: 'M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2v10z' },
      ],
    },
    {
      title: 'Sistem & Data',
      items: [
        { id: 'infra', label: 'Infrastruktur', icon: 'M4 6h16v4H4V6zm0 8h16v4H4v-4zm4-6h.01M8 16h.01' },
        { id: 'security', label: 'Keamanan', icon: 'M12 2l7 4v6c0 5-3.5 9-7 10-3.5-1-7-5-7-10V6l7-4zm-2 10l2 2 4-4' },
        { id: 'platform', label: 'Kontrol Platform', icon: 'M12 2l3 7h7l-5.5 4.5L18.5 21 12 16.5 5.5 21l2-7.5L2 9h7l3-7z' },
        { id: 'analytics', label: 'Analitik', icon: 'M4 19h16M7 16v-5m5 5V8m5 8v-3' },
        { id: 'moderation', label: 'Moderasi', icon: 'M12 3l7 4v5c0 4.5-3 7.8-7 9-4-1.2-7-4.5-7-9V7l7-4z' },
      ],
    },
    {
      title: 'Developer',
      items: [
        { id: 'logs', label: 'Audit Logs', icon: 'M6 4h12v16H6V4zm3 4h6m-6 4h6m-6 4h4' },
        { id: 'console', label: 'SQL & Sesi', icon: 'M4 17l6-6-6-6m8 14h8' },
        { id: 'settings', label: 'Pengaturan', icon: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zm7.4-3a7.4 7.4 0 0 0-.1-1l2-1.5-2-3.4-2.3.9a7.6 7.6 0 0 0-1.7-1L15 3.5h-4L10.7 6a7.6 7.6 0 0 0-1.7 1l-2.3-.9-2 3.4 2 1.5a7.4 7.4 0 0 0 0 2l-2 1.5 2 3.4 2.3-.9a7.6 7.6 0 0 0 1.7 1l.3 2.5h4l.3-2.5a7.6 7.6 0 0 0 1.7-1l2.3.9 2-3.4-2-1.5c.1-.3.1-.7.1-1z' },
      ],
    },
  ];

  function parseHashTab(): Tab {
    const raw = window.location.hash.replace(/^#\/?/, '').trim().toLowerCase() as Tab;
    return validTabs.includes(raw) ? raw : 'overview';
  }

  let checking = $state(true);
  let owner = $state<OwnerIdentity | null>(null);
  let activeTab = $state<Tab>(typeof window !== 'undefined' ? parseHashTab() : 'overview');
  let snapshot = $state<SystemSnapshot | null>(null);
  let connState = $state<ConnectionState>('offline');
  let paletteOpen = $state(false);
 let mobileNav = $state(false);
 let dark = $state(false);
 const activeLabel = $derived(navGroups.flatMap(g => g.items).find(item => item.id === activeTab)?.label ?? 'Overview');
 function toggleTheme() { dark = !dark; document.documentElement.dataset.theme = dark ? 'dark' : 'light'; localStorage.setItem('pibot-owner-theme', dark ? 'dark' : 'light'); }
  let sse: SSEController | null = null;

  const downCount = $derived(
    (snapshot?.services ?? []).filter((s) => s.status === 'down').length
  );

  const ownerInitials = $derived(
    (owner?.name ?? 'O')
      .trim()
      .split(/\s+/)
      .slice(0, 2)
      .map((part) => part[0]?.toUpperCase() ?? '')
      .join('') || 'O'
  );

  function navigate(tab: Tab) {
    activeTab = tab;
    mobileNav = false;
    if (window.location.hash !== `#/${tab}`) {
      window.location.hash = `#/${tab}`;
    }
  }

  function startStream() {
    sse?.close();
    sse = connectHealthStream({
      onSnapshot: (snap) => (snapshot = snap),
      onState: (state) => (connState = state),
    });
  }

  function handleLogin(ident: OwnerIdentity) {
    owner = ident;
    startStream();
    if (!window.location.hash) {
      window.location.hash = `#/${activeTab}`;
    }
  }

  async function handleLogout() {
    sse?.close();
    sse = null;
    try {
      await api.logout();
    } catch {
      // Ignore logout network error.
    }
    owner = null;
    snapshot = null;
    connState = 'offline';
  }

  function connPillClass(state: ConnectionState): string {
    if (state === 'live') return 'live';
    if (state === 'reconnecting' || state === 'connecting') return 'warn';
    return 'bad';
  }

  onMount(() => {
    dark = localStorage.getItem('pibot-owner-theme') === 'dark';
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    const onHashChange = () => {
      activeTab = parseHashTab();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (owner) paletteOpen = !paletteOpen;
      } else if (e.key === 'Escape' && paletteOpen) {
        paletteOpen = false;
      }
    };
    window.addEventListener('hashchange', onHashChange);
    window.addEventListener('keydown', onKeyDown);

    void (async () => {
      try {
        const res = await api.me();
        owner = res.owner;
        startStream();
        if (!window.location.hash) {
          window.location.hash = `#/${activeTab}`;
        }
      } catch {
        owner = null;
      } finally {
        checking = false;
      }
    })();

    return () => {
      window.removeEventListener('hashchange', onHashChange);
      window.removeEventListener('keydown', onKeyDown);
      sse?.close();
    };
  });
</script>

{#if checking}
  <div class="login-page">
    <div class="muted">Memeriksa sesi Owner...</div>
  </div>
{:else if !owner}
  <LoginView onLogin={handleLogin} />
{:else}
  <div class="app-shell">
    <aside class={["sidebar", { "mobile-open": mobileNav }]} aria-label="Navigasi Owner Panel">
      <button type="button" class="btn mobile-close" onclick={() => mobileNav = false}>Tutup navigasi</button>
      <div class="brand">
        <div class="brand-mark-wrap">
          <div class="brand-logo" aria-hidden="true">
            <svg viewBox="0 0 686 529" width="22" height="17" fill="none">
              <path d="M 59,143 H 42 A 32,32 0 0 0 10,175 V 260 A 32,32 0 0 0 42,292 H 59 Z" fill="#0b4a2b" />
              <path d="M 627,143 H 644 A 32,32 0 0 1 676,175 V 260 A 32,32 0 0 1 644,292 H 627 Z" fill="#0b4a2b" />
              <rect x="80" y="10" width="526" height="415" rx="85" ry="85" fill="#0b4a2b" />
              <path d="M 170,415 V 519 L 286,425 Z" fill="#0b4a2b" />
              <rect x="189" y="155" width="66" height="109" rx="33" ry="33" fill="#0EB853" />
              <rect x="431" y="155" width="66" height="109" rx="33" ry="33" fill="#0EB853" />
              <path d="M 275,312 Q 343,360 411,312" stroke="#0EB853" stroke-width="18" stroke-linecap="round" fill="none" />
            </svg>
          </div>
          <div style="min-width: 0;">
            <div class="brand-sub">Pibot.id</div>
            <div class="brand-title">Owner Panel</div>
          </div>
        </div>
        <span class="conn-pill {connPillClass(connState)}" title="Status koneksi real-time SSE">
          <span class="dot"></span>
          {connState}
        </span>
      </div>

      <button
        class="sidebar-search"
        type="button"
        onclick={() => (paletteOpen = true)}
        aria-label="Buka pencarian cepat"
      >
        <span class="sidebar-search-left">
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <circle cx="11" cy="11" r="8"></circle>
            <path d="m21 21-4.35-4.35"></path>
          </svg>
          <span>Cari cepat...</span>
        </span>
        <span class="kbd-hint">Ctrl+K</span>
      </button>

      <div class="nav-scroll">
        {#each navGroups as group (group.title)}
          <div class="nav-group">
            <div class="nav-group-label">{group.title}</div>
            <nav class="nav-list" aria-label={group.title}>
              {#each group.items as tab (tab.id)}
                <button
                  type="button"
                  class="nav-btn {activeTab === tab.id ? 'active' : ''}"
                  aria-current={activeTab === tab.id ? 'page' : undefined}
                  onclick={() => navigate(tab.id)}
                >
                  <span class="nav-btn-inner">
                    <svg class="nav-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                      <path d={tab.icon}></path>
                    </svg>
                    <span>{tab.label}</span>
                  </span>
                  {#if tab.id === 'overview' && downCount > 0}
                    <span class="nav-alert-badge" title="{downCount} layanan down">{downCount}</span>
                  {/if}
                </button>
              {/each}
            </nav>
          </div>
        {/each}
      </div>

      <div class="sidebar-footer">
        <div class="owner-profile">
          <div class="owner-avatar" aria-hidden="true">{ownerInitials}</div>
          <div style="min-width: 0; flex: 1;">
            <div class="owner-name">{owner.name}</div>
            <div class="owner-email">{owner.email}</div>
          </div>
        </div>
        <button class="sidebar-logout" type="button" onclick={handleLogout}>
          <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"></path>
            <polyline points="16 17 21 12 16 7"></polyline>
            <line x1="21" y1="12" x2="9" y2="12"></line>
          </svg>
          <span>Keluar</span>
        </button>
      </div>
    </aside>

    <main class="main">
      <header class="workspace-header">
        <div class="row">
          <button class="btn mobile-menu" type="button" aria-label="Toggle navigasi" aria-expanded={mobileNav} onclick={() => mobileNav = !mobileNav}><svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16"/></svg></button>
          <span class="workspace-label">Pibot.id</span><span class="breadcrumb-sep">/</span><strong>{activeLabel}</strong>
        </div>
        <div class="row">
          <button type="button" class="btn header-search" onclick={() => paletteOpen = true}>Cari <span class="kbd-hint">Ctrl K</span></button>
          <button class="btn" type="button" title={dark ? 'Tema terang' : 'Tema gelap'} aria-label={dark ? 'Tema terang' : 'Tema gelap'} onclick={toggleTheme}>
            {#if dark}<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l2 2m10 10 2 2M5 19l2-2M17 7l2-2"/></svg>{:else}<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M21 13a9 9 0 1 1-10-10 7 7 0 0 0 10 10Z"/></svg>{/if}
          </button>
          <span class="header-live"><i class={["dot", { online: connState === 'live' }]}></i>{connState === 'live' ? 'Terhubung' : connState}</span>
        </div>
      </header>
      {#if activeTab === 'overview'}
        <OverviewView {snapshot} onNavigate={navigate} ownerName={owner.name} />
      {:else if activeTab === 'platform'}
        <PlatformView {snapshot} />
      {:else if activeTab === 'users'}
        <UsersView />
      {:else if activeTab === 'bots'}
        <BotsView />
      {:else if activeTab === 'groups'}
        <GroupsView />
      {:else if activeTab === 'billing'}
        <BillingView />
      {:else if activeTab === 'ops'}
        <OpsView />
      {:else if activeTab === 'infra'}
        <InfraView />
      {:else if activeTab === 'security'}
        <SecurityView />
      {:else if activeTab === 'analytics'}
        <AnalyticsView />
      {:else if activeTab === 'moderation'}
        <ModerationView />
      {:else if activeTab === 'logs'}
        <LogsView />
      {:else if activeTab === 'console'}
        <ConsoleView />
      {:else if activeTab === 'settings'}
        <SettingsView />
      {/if}
    </main>
  </div>
{/if}

<CommandPalette open={paletteOpen} onClose={() => (paletteOpen = false)} onNavigate={navigate} />
<ConfirmModal />
<ToastHost />
