// ===== Custom Workspace Picker Controller (syncs with #active-session-select) =====
(function initCustomWorkspacePicker() {
  const root = document.getElementById('workspace-picker');
  const select = document.getElementById('active-session-select');
  const trigger = document.getElementById('ws-picker-trigger');
  const label = document.getElementById('ws-picker-label');
  const menu = document.getElementById('ws-picker-menu');
  const list = document.getElementById('ws-picker-list');
  const countEl = document.getElementById('ws-picker-count');
  const addBtn = document.getElementById('ws-picker-add');
  if (!root || !select || !trigger || !label || !menu || !list) return;

  function renderOptions() {
    const opts = Array.from(select.options || []);
    const realOpts = opts.filter((o) => o.value !== '');
    const selectedOpt = opts.find((o) => o.value === select.value) || opts[0];

    if (selectedOpt && selectedOpt.value) {
      const selTitle = (selectedOpt.dataset.label || selectedOpt.textContent || '').trim();
      label.textContent = selTitle || 'Bot WhatsApp';
    } else {
      label.textContent = selectedOpt ? selectedOpt.textContent.trim() : 'Belum ada nomor WA';
    }
    if (countEl) countEl.textContent = String(realOpts.length);

    list.innerHTML = '';
    if (realOpts.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'ws-picker-empty';
      empty.textContent = 'Belum ada perangkat WhatsApp tertaut.';
      list.appendChild(empty);
      return;
    }

    for (const opt of realOpts) {
      const isSelected = opt.value === select.value;
      const itemTitle = (opt.dataset.label || opt.textContent || 'Bot WhatsApp').trim();
      const itemPhone = (opt.dataset.phone || '').trim();
      const itemStatus = (opt.dataset.status || 'offline').trim().toLowerCase();
      const itemPlanRaw = (opt.dataset.plan || 'free').trim().toLowerCase();
      const itemPlanKey = itemPlanRaw.startsWith('max') ? 'max' : itemPlanRaw.startsWith('pro') ? 'pro' : 'free';
      const itemPlanLabel = itemPlanKey.toUpperCase();
      const isOnline = itemStatus === 'online' || itemStatus === 'connected';

      const btn = document.createElement('button');
      btn.type = 'button';
      btn.role = 'option';
      btn.setAttribute('aria-selected', String(isSelected));
      btn.className = 'ws-picker-item' + (isSelected ? ' is-selected' : '');

      const left = document.createElement('span');
      left.className = 'ws-picker-item-left';

      const avatar = document.createElement('span');
      avatar.className = 'ws-picker-avatar' + (isOnline ? ' is-online' : '');
      const icon = document.createElement('span');
      icon.className = 'material-symbols-outlined text-[17px] leading-none';
      icon.setAttribute('aria-hidden', 'true');
      icon.textContent = 'smartphone';
      const dot = document.createElement('span');
      dot.className = 'ws-picker-dot' + (isOnline ? ' is-online' : '');
      avatar.appendChild(icon);
      avatar.appendChild(dot);

      const info = document.createElement('span');
      info.className = 'ws-picker-item-info';

      const titleRow = document.createElement('span');
      titleRow.className = 'ws-picker-item-title-row';

      const titleEl = document.createElement('span');
      titleEl.className = 'ws-picker-item-title';
      titleEl.textContent = itemTitle;

      const planEl = document.createElement('span');
      planEl.className = 'ws-picker-plan is-' + itemPlanKey;
      planEl.textContent = itemPlanLabel;

      titleRow.appendChild(titleEl);
      titleRow.appendChild(planEl);

      const subEl = document.createElement('span');
      subEl.className = 'ws-picker-item-sub' + (itemPhone ? '' : ' is-unlinked');
      subEl.textContent = itemPhone || 'Belum ditautkan';

      info.appendChild(titleRow);
      info.appendChild(subEl);
      left.appendChild(avatar);
      left.appendChild(info);
      btn.appendChild(left);

      if (isSelected) {
        const chk = document.createElement('span');
        chk.className = 'ws-picker-check material-symbols-outlined';
        chk.setAttribute('aria-hidden', 'true');
        chk.textContent = 'check_circle';
        btn.appendChild(chk);
      }

      btn.addEventListener('click', () => {
        if (select.value !== opt.value) {
          select.value = opt.value;
          select.dispatchEvent(new Event('change', { bubbles: true }));
        }
        renderOptions();
        closeMenu();
      });

      list.appendChild(btn);
    }
  }

  function openMenu() {
    renderOptions();
    menu.hidden = false;
    root.classList.add('is-open');
    trigger.setAttribute('aria-expanded', 'true');
  }

  function closeMenu() {
    menu.hidden = true;
    root.classList.remove('is-open');
    trigger.setAttribute('aria-expanded', 'false');
  }

  trigger.addEventListener('click', (e) => {
    e.stopPropagation();
    if (menu.hidden) openMenu();
    else closeMenu();
  });

  if (addBtn) {
    addBtn.addEventListener('click', () => {
      closeMenu();
      document.dispatchEvent(new CustomEvent('pibot:open-new-bot-modal'));
    });
  }

  document.addEventListener('click', (e) => {
    if (!root.contains(e.target)) closeMenu();
  });

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && !menu.hidden) closeMenu();
  });

  select.addEventListener('change', renderOptions);

  const observer = new MutationObserver(() => renderOptions());
  observer.observe(select, { childList: true, subtree: true, attributes: true });

  renderOptions();
})();
