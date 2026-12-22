// ===== Pibot Global Custom Select Enhancer =====
(function initPivkoGlobalSelects() {
  const ENHANCED_ATTR = 'data-pv-select-enhanced';
  const instances = new Map();
  let activePortal = null;
  let activeTrigger = null;
  let activeSelect = null;

  // Patch HTMLSelectElement.prototype.value setter once so programmatic updates
  // (e.g. select.value = 'pro30' in dashboard.js/admin.js) immediately refresh our custom UI.
  const valueDesc = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value');
  if (valueDesc && valueDesc.set && !HTMLSelectElement.prototype.__pvPatched) {
    Object.defineProperty(HTMLSelectElement.prototype, '__pvPatched', { value: true });
    Object.defineProperty(HTMLSelectElement.prototype, 'value', {
      configurable: true,
      get() {
        return valueDesc.get.call(this);
      },
      set(val) {
        valueDesc.set.call(this, val);
        const inst = instances.get(this);
        if (inst) inst.syncLabel();
      },
    });
  }

  function createChevronSvg() {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', '0 0 20 20');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('aria-hidden', 'true');
    svg.classList.add('pv-select-chevron');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('d', 'M5.5 7.75 10 12.25l4.5-4.5');
    path.setAttribute('stroke', 'currentColor');
    path.setAttribute('stroke-width', '1.8');
    path.setAttribute('stroke-linecap', 'round');
    path.setAttribute('stroke-linejoin', 'round');
    svg.appendChild(path);
    return svg;
  }

  function createCheckSvg() {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('viewBox', '0 0 20 20');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('aria-hidden', 'true');
    svg.classList.add('pv-select-check');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('d', 'M4.5 10.5 8.2 14.2 15.8 6.3');
    path.setAttribute('stroke', 'currentColor');
    path.setAttribute('stroke-width', '2');
    path.setAttribute('stroke-linecap', 'round');
    path.setAttribute('stroke-linejoin', 'round');
    svg.appendChild(path);
    return svg;
  }

  function closeActivePortal() {
    if (activePortal) {
      activePortal.remove();
      activePortal = null;
    }
    if (activeTrigger) {
      activeTrigger.classList.remove('is-open');
      activeTrigger.setAttribute('aria-expanded', 'false');
      activeTrigger = null;
    }
    activeSelect = null;
  }

  function positionPortal(portal, trigger) {
    const rect = trigger.getBoundingClientRect();
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const width = Math.max(rect.width, 190);
    portal.style.width = Math.min(width, vw - 24) + 'px';

    const portalHeight = Math.min(portal.offsetHeight || 260, 310);
    const spaceBelow = vh - rect.bottom - 12;
    const spaceAbove = rect.top - 12;
    const openUp = spaceBelow < portalHeight && spaceAbove > spaceBelow;

    let left = rect.left;
    if (left + width > vw - 12) {
      left = Math.max(12, vw - width - 12);
    }

    portal.style.left = left + 'px';
    if (openUp) {
      portal.classList.add('is-up');
      portal.style.top = Math.max(12, rect.top - portal.offsetHeight - 6) + 'px';
    } else {
      portal.classList.remove('is-up');
      portal.style.top = Math.min(vh - portal.offsetHeight - 12, rect.bottom + 6) + 'px';
    }
  }

  function openPortal(select, trigger, syncLabel) {
    if (activeSelect === select) {
      closeActivePortal();
      return;
    }
    closeActivePortal();

    const portal = document.createElement('div');
    portal.className = 'pv-select-portal';
    portal.setAttribute('role', 'listbox');

    const opts = Array.from(select.options || []);
    let filterText = '';
    let highlightIdx = Math.max(0, opts.findIndex((o) => o.value === select.value));

    let searchInput = null;
    if (opts.length > 8) {
      const searchBox = document.createElement('div');
      searchBox.className = 'pv-select-search-box';
      searchInput = document.createElement('input');
      searchInput.type = 'search';
      searchInput.className = 'pv-select-search';
      searchInput.placeholder = 'Cari pilihan...';
      searchInput.addEventListener('input', () => {
        filterText = searchInput.value.trim().toLowerCase();
        highlightIdx = 0;
        renderList();
      });
      searchBox.appendChild(searchInput);
      portal.appendChild(searchBox);
    }

    const listEl = document.createElement('div');
    listEl.className = 'pv-select-options';
    portal.appendChild(listEl);

    function renderList() {
      listEl.innerHTML = '';
      const filtered = opts.filter((o) =>
        !filterText || (o.textContent || '').toLowerCase().includes(filterText)
      );

      if (filtered.length === 0) {
        const empty = document.createElement('div');
        empty.className = 'pv-select-empty';
        empty.textContent = 'Tidak ada pilihan cocok.';
        listEl.appendChild(empty);
        return;
      }

      filtered.forEach((opt, idx) => {
        const isSelected = opt.value === select.value;
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.setAttribute('role', 'option');
        btn.setAttribute('aria-selected', String(isSelected));
        btn.disabled = opt.disabled;
        btn.className =
          'pv-select-option' +
          (isSelected ? ' is-selected' : '') +
          (idx === highlightIdx ? ' is-highlighted' : '');

        const txt = document.createElement('span');
        txt.className = 'pv-select-option-text';
        txt.textContent = opt.textContent ? opt.textContent.trim() : opt.value;
        btn.appendChild(txt);

        if (isSelected) {
          btn.appendChild(createCheckSvg());
        }

        btn.addEventListener('click', (e) => {
          e.stopPropagation();
          if (opt.disabled) return;
          const changed = select.value !== opt.value;
          select.value = opt.value;
          syncLabel();
          if (changed) {
            select.dispatchEvent(new Event('change', { bubbles: true }));
            select.dispatchEvent(new Event('input', { bubbles: true }));
          }
          closeActivePortal();
          trigger.focus();
        });

        listEl.appendChild(btn);
      });
    }

    renderList();
    document.body.appendChild(portal);
    positionPortal(portal, trigger);

    trigger.classList.add('is-open');
    trigger.setAttribute('aria-expanded', 'true');
    activePortal = portal;
    activeTrigger = trigger;
    activeSelect = select;

    if (searchInput) {
      setTimeout(() => searchInput.focus(), 10);
    }

    const activeBtn = listEl.querySelector('.pv-select-option.is-selected');
    if (activeBtn) {
      activeBtn.scrollIntoView({ block: 'nearest' });
    }
  }

  function enhanceSelect(select) {
    if (!select || select.tagName !== 'SELECT') return;
    if (select.id === 'active-session-select') return;
    if (select.hasAttribute(ENHANCED_ATTR) || select.hasAttribute('data-native-select')) return;
    if (select.multiple || Number(select.size) > 1) return;

    select.setAttribute(ENHANCED_ATTR, '1');

    const wrap = document.createElement('div');
    wrap.className = 'pv-select-wrap';
    if (select.classList.contains('search-input')) {
      wrap.classList.add('pv-inline');
    }

    const parent = select.parentNode;
    if (!parent) return;
    parent.insertBefore(wrap, select);
    wrap.appendChild(select);

    select.classList.add('pv-select-native-hidden');
    select.tabIndex = -1;

    const trigger = document.createElement('button');
    trigger.type = 'button';
    trigger.className = 'pv-select-trigger';
    trigger.setAttribute('aria-haspopup', 'listbox');
    trigger.setAttribute('aria-expanded', 'false');
    if (select.getAttribute('aria-label')) {
      trigger.setAttribute('aria-label', select.getAttribute('aria-label'));
    }

    const labelEl = document.createElement('span');
    labelEl.className = 'pv-select-label';
    trigger.appendChild(labelEl);
    trigger.appendChild(createChevronSvg());
    wrap.appendChild(trigger);

    function syncLabel() {
      const selected = select.options[select.selectedIndex] || select.options[0];
      const text = selected ? selected.textContent.trim() : 'Pilih...';
      labelEl.textContent = text;
      labelEl.classList.toggle('is-placeholder', !selected || selected.value === '');
      trigger.disabled = select.disabled;
      wrap.hidden = select.hidden;
    }

    trigger.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (select.disabled) return;
      openPortal(select, trigger, syncLabel);
    });

    trigger.addEventListener('keydown', (e) => {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        openPortal(select, trigger, syncLabel);
      }
    });

    select.addEventListener('change', syncLabel);

    // Block any forwarded clicks (e.g. from wrapping <label> or <label for="...">)
    // from ever opening the native browser <select> popup; open our custom portal instead.
    select.addEventListener('mousedown', (e) => {
      e.preventDefault();
      e.stopPropagation();
    });
    select.addEventListener('click', (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (select.disabled) return;
      trigger.focus();
      openPortal(select, trigger, syncLabel);
    });

    const optObs = new MutationObserver(syncLabel);
    optObs.observe(select, { childList: true, subtree: true, attributes: true, attributeFilter: ['disabled', 'hidden'] });

    instances.set(select, { wrap, trigger, syncLabel });
    syncLabel();
  }

  function scanAll() {
    document.querySelectorAll('select').forEach(enhanceSelect);
  }

  document.addEventListener('click', (e) => {
    const label = e.target.closest?.('label');
    if (label && !e.target.closest?.('.pv-select-trigger') && !e.target.closest?.('.pv-select-portal')) {
      const ctrl = label.control;
      if (ctrl && ctrl.tagName === 'SELECT' && instances.has(ctrl)) {
        e.preventDefault();
        e.stopPropagation();
        const inst = instances.get(ctrl);
        if (!ctrl.disabled && inst) {
          inst.trigger.focus();
          openPortal(ctrl, inst.trigger, inst.syncLabel);
        }
        return;
      }
    }
    if (!activePortal) return;
    if (activePortal.contains(e.target) || (activeTrigger && activeTrigger.contains(e.target))) return;
    closeActivePortal();
  }, true);

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && activePortal) {
      const trig = activeTrigger;
      closeActivePortal();
      if (trig) trig.focus();
    }
  });

  window.addEventListener('resize', () => {
    if (activePortal && activeTrigger) positionPortal(activePortal, activeTrigger);
  });

  window.addEventListener(
    'scroll',
    (e) => {
      if (!activePortal) return;
      if (activePortal.contains(e.target)) return;
      if (activeTrigger) positionPortal(activePortal, activeTrigger);
    },
    true
  );

  // Enhance existing selects and watch for dynamically added ones
  scanAll();
  const domObs = new MutationObserver((mutations) => {
    for (const m of mutations) {
      for (const node of m.addedNodes) {
        if (node.nodeType !== 1) continue;
        if (node.tagName === 'SELECT') enhanceSelect(node);
        else if (node.querySelectorAll) node.querySelectorAll('select').forEach(enhanceSelect);
      }
    }
  });
  domObs.observe(document.body, { childList: true, subtree: true });
})();
