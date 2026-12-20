(() => {
  const MOBILE_BP = 54 * 16;
  const SIDEBAR_KEY = 'studio-sidebar-collapsed';
  const lastFocusMap = new WeakMap();
  const comboTimers = new WeakMap();
  const comboAborts = new WeakMap();
  let pendingConfirmForm = null;

  function isMobile() {
    return window.innerWidth <= MOBILE_BP;
  }

  function readCollapsed() {
    try {
      return localStorage.getItem(SIDEBAR_KEY) === '1';
    } catch {
      return false;
    }
  }

  function writeCollapsed(val) {
    try {
      localStorage.setItem(SIDEBAR_KEY, val ? '1' : '0');
    } catch {
      // Storage blocked; keep state in memory only.
    }
  }

  function syncShell() {
    const shell = document.getElementById('shell');
    const toggle = document.getElementById('toggle');
    if (shell && !shell.classList.contains('shell--auth')) {
      const collapsed = !isMobile() && readCollapsed();
      shell.classList.toggle('shell--collapsed', collapsed);
      if (toggle) {
        toggle.hidden = false;
        toggle.setAttribute('aria-expanded', String(!collapsed));
      }
    }
    const theme = document.getElementById('theme');
    if (theme) theme.hidden = false;
  }

  function closeDrawer() {
    const side = document.getElementById('side');
    const backdrop = document.getElementById('drawer-backdrop');
    const toggle = document.getElementById('toggle');
    const more = document.getElementById('mobile-more');
    if (side) side.removeAttribute('data-drawer-open');
    if (backdrop) backdrop.hidden = true;
    if (toggle && isMobile()) toggle.setAttribute('aria-expanded', 'false');
    if (more) more.setAttribute('aria-expanded', 'false');
  }

  function openDrawer() {
    const side = document.getElementById('side');
    const backdrop = document.getElementById('drawer-backdrop');
    const toggle = document.getElementById('toggle');
    const more = document.getElementById('mobile-more');
    if (!side) return;
    side.setAttribute('data-drawer-open', 'true');
    if (backdrop) backdrop.hidden = false;
    if (toggle) toggle.setAttribute('aria-expanded', 'true');
    if (more) more.setAttribute('aria-expanded', 'true');
    const first = side.querySelector('a, button');
    if (first) first.focus();
  }

  function openDialog(dialog, trigger) {
    if (!dialog || typeof dialog.showModal !== 'function') return;
    if (trigger) lastFocusMap.set(dialog, trigger);
    if (!dialog.open) dialog.showModal();
    const target = dialog.querySelector('[autofocus], [data-dialog-body] input:not([type="hidden"]), [data-dialog-body] select, [data-dialog-body] textarea, [data-dialog-body] button');
    if (target) target.focus();
  }

  function closeDialog(dialog) {
    if (!dialog || !dialog.open) return;
    dialog.close();
  }

  function closeAllDialogs() {
    for (const id of ['modal-dialog', 'sheet-dialog', 'confirm-dialog']) {
      closeDialog(document.getElementById(id));
    }
  }

  function showToast(message, kind) {
    const region = document.getElementById('toast-region');
    if (!region || !message) return;
    const toast = document.createElement('div');
    toast.className = 'toast' + (kind === 'error' ? ' toast--error' : kind === 'success' ? ' toast--success' : '');
    toast.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    const text = document.createElement('span');
    text.textContent = message;
    const close = document.createElement('button');
    close.type = 'button';
    close.className = 'toast__close';
    close.setAttribute('aria-label', 'Fechar notificação');
    close.textContent = '×';
    close.addEventListener('click', () => toast.remove());
    toast.append(text, close);
    region.appendChild(toast);
    window.setTimeout(() => {
      if (toast.isConnected) toast.remove();
    }, 5000);
  }

  function closeAllDropdowns(except) {
    for (const menu of document.querySelectorAll('.dropdown__menu:not([hidden])')) {
      if (except && menu === except) continue;
      menu.hidden = true;
      const btn = menu.closest('[data-dropdown]')?.querySelector('[data-dropdown-toggle]');
      if (btn) btn.setAttribute('aria-expanded', 'false');
    }
  }

  function updateDialogTitle(dialog) {
    const body = dialog.querySelector('[data-dialog-body]');
    const heading = body?.querySelector('[data-dialog-title]');
    const titleEl = dialog.querySelector('.dialog__header h2');
    if (heading && titleEl) titleEl.textContent = heading.dataset.dialogTitle;
  }

  function runComboboxLookup(root, query, cursor) {
    const url = root.dataset.lookupUrl;
    const results = root.querySelector('[data-combobox-results]');
    if (!url || !results) return;
    const prev = comboAborts.get(root);
    if (prev) prev.abort();
    const ctrl = new AbortController();
    comboAborts.set(root, ctrl);

    const form = new URLSearchParams();
    form.set('q', query || '');
    if (cursor) form.set('after', cursor);

    results.hidden = false;
    if (!cursor) results.innerHTML = '<div class="combobox__empty">Buscando clientes...</div>';

    fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: form.toString(),
      signal: ctrl.signal,
      credentials: 'same-origin'
    })
      .then(res => {
        if (!res.ok) throw new Error('lookup_failed');
        return res.text();
      })
      .then(html => {
        if (cursor) {
          const loadMore = results.querySelector('[data-combobox-more]');
          if (loadMore) loadMore.remove();
          results.insertAdjacentHTML('beforeend', html);
        } else {
          results.innerHTML = html;
        }
      })
      .catch(err => {
        if (err && err.name === 'AbortError') return;
        results.innerHTML = '<div class="combobox__empty">Não foi possível buscar agora.</div>';
      });
  }

  document.addEventListener('DOMContentLoaded', syncShell);
  document.addEventListener('htmx:afterSwap', event => {
    syncShell();
    const target = event.detail?.target;
    if (target && target.matches?.('[data-dialog-body]')) {
      const dialog = target.closest('dialog');
      if (dialog) {
        updateDialogTitle(dialog);
        openDialog(dialog, event.detail?.elt || document.activeElement);
      }
    }
  });

  document.addEventListener('close', event => {
    const dialog = event.target;
    if (!(dialog instanceof HTMLDialogElement)) return;
    if (dialog.id === 'confirm-dialog') pendingConfirmForm = null;
    const opener = lastFocusMap.get(dialog);
    if (opener && opener.isConnected && typeof opener.focus === 'function') {
      opener.focus();
    }
  }, true);

  // HTMX server-triggered overlay/toast events.
  document.body?.addEventListener('closeOverlay', closeAllDialogs);
  document.addEventListener('closeOverlay', closeAllDialogs);
  document.addEventListener('showToast', event => {
    const d = event.detail || {};
    showToast(d.message || d.value || '', d.kind || 'success');
  });

  // Allow 400/409/422 validation swaps into dialog/form targets without wiping workspace on 5xx.
  document.addEventListener('htmx:beforeSwap', event => {
    const xhr = event.detail?.xhr;
    if (!xhr) return;
    const status = xhr.status;
    if (status === 400 || status === 409 || status === 422) {
      const target = event.detail?.target;
      if (target && (target.closest('dialog') || target.dataset.swapErrors === 'true')) {
        event.detail.shouldSwap = true;
        event.detail.isError = false;
      }
    } else if (status >= 500) {
      event.detail.shouldSwap = false;
      showToast('Não foi possível concluir a operação. Tente novamente.', 'error');
    }
  });

  document.addEventListener('htmx:sendError', () => {
    showToast('Falha de conexão. Verifique sua rede e tente novamente.', 'error');
  });

  // Confirm AlertDialog interception for destructive forms.
  document.addEventListener('submit', event => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    if (form.dataset.confirm && form.dataset.confirmed !== '1') {
      const dlg = document.getElementById('confirm-dialog');
      if (dlg && typeof dlg.showModal === 'function') {
        event.preventDefault();
        pendingConfirmForm = form;
        const msg = dlg.querySelector('[data-confirm-message]');
        const title = dlg.querySelector('#confirm-dialog-title');
        const btn = dlg.querySelector('[data-confirm-accept]');
        if (title) title.textContent = form.dataset.confirmTitle || 'Confirmar ação';
        if (msg) msg.textContent = form.dataset.confirm;
        if (btn) btn.textContent = form.dataset.confirmLabel || 'Confirmar';
        openDialog(dlg, form.querySelector('button[type="submit"], button') || document.activeElement);
        return;
      }
    }
    delete form.dataset.confirmed;
    // Double-submit guard on normal non-GET forms.
    if (form.method.toLowerCase() === 'post' && !form.hasAttribute('hx-post')) {
      const btn = form.querySelector('button[type="submit"]');
      if (btn && btn.disabled) {
        event.preventDefault();
        return;
      }
      if (btn) {
        window.setTimeout(() => { btn.disabled = true; }, 0);
      }
    }
  });

  document.addEventListener('click', event => {
    const target = event.target;
    if (!(target instanceof Element)) return;

    // Dialog backdrop click closes non-destructive modal/sheet.
    if (target instanceof HTMLDialogElement && target.open && target.id !== 'confirm-dialog') {
      closeDialog(target);
      return;
    }

    const closeBtn = target.closest('[data-dialog-close]');
    if (closeBtn) {
      closeDialog(closeBtn.closest('dialog'));
      return;
    }

    if (target.closest('[data-confirm-accept]') && pendingConfirmForm) {
      const form = pendingConfirmForm;
      pendingConfirmForm = null;
      closeDialog(document.getElementById('confirm-dialog'));
      form.dataset.confirmed = '1';
      if (typeof form.requestSubmit === 'function') form.requestSubmit();
      else form.submit();
      return;
    }

    if (target.id === 'drawer-backdrop') {
      closeDrawer();
      return;
    }

    const toggle = target.closest('#toggle');
    if (toggle) {
      if (isMobile()) {
        const side = document.getElementById('side');
        if (side?.getAttribute('data-drawer-open') === 'true') closeDrawer();
        else openDrawer();
      } else {
        const shell = document.getElementById('shell');
        if (!shell) return;
        const next = !shell.classList.contains('shell--collapsed');
        shell.classList.toggle('shell--collapsed', next);
        writeCollapsed(next);
        toggle.setAttribute('aria-expanded', String(!next));
      }
      return;
    }

    if (target.closest('#mobile-more')) {
      const side = document.getElementById('side');
      if (side?.getAttribute('data-drawer-open') === 'true') closeDrawer();
      else openDrawer();
      return;
    }

    // Dropdown toggle & outside close.
    const ddToggle = target.closest('[data-dropdown-toggle]');
    if (ddToggle) {
      const menu = ddToggle.closest('[data-dropdown]')?.querySelector('.dropdown__menu');
      if (menu) {
        const willOpen = menu.hidden;
        closeAllDropdowns(menu);
        menu.hidden = !willOpen;
        ddToggle.setAttribute('aria-expanded', String(willOpen));
        if (willOpen) menu.querySelector('.dropdown__item')?.focus();
      }
      return;
    }
    if (!target.closest('.dropdown__menu')) {
      closeAllDropdowns();
    }

    // Combobox option select or load more.
    const comboOpt = target.closest('[data-combobox-option]');
    if (comboOpt) {
      const root = comboOpt.closest('[data-combobox]');
      if (root) {
        const hidden = root.querySelector('[data-combobox-value]');
        const input = root.querySelector('[data-combobox-input]');
        const results = root.querySelector('[data-combobox-results]');
        if (hidden) hidden.value = comboOpt.dataset.value || '';
        if (input) input.value = comboOpt.dataset.label || '';
        if (results) results.hidden = true;
        input?.focus();
      }
      return;
    }
    const comboMore = target.closest('[data-combobox-more]');
    if (comboMore) {
      const root = comboMore.closest('[data-combobox]');
      const input = root?.querySelector('[data-combobox-input]');
      if (root) runComboboxLookup(root, input?.value || '', comboMore.dataset.cursor || '');
      return;
    }
    if (!target.closest('[data-combobox]')) {
      for (const list of document.querySelectorAll('[data-combobox-results]:not([hidden])')) {
        list.hidden = true;
      }
    }

    // Close mobile drawer when selecting a navigation link inside it.
    if (isMobile() && target.closest('#side a')) {
      closeDrawer();
    }
  });

  // Combobox debounced input & keyboard nav.
  document.addEventListener('input', event => {
    const input = event.target;
    if (!(input instanceof HTMLInputElement) || !input.matches('[data-combobox-input]')) return;
    const root = input.closest('[data-combobox]');
    if (!root) return;
    const hidden = root.querySelector('[data-combobox-value]');
    if (hidden) hidden.value = '';
    const prevTimer = comboTimers.get(root);
    if (prevTimer) window.clearTimeout(prevTimer);
    comboTimers.set(root, window.setTimeout(() => {
      runComboboxLookup(root, input.value.trim(), '');
    }, 300));
  });

  document.addEventListener('focusin', event => {
    const input = event.target;
    if (!(input instanceof HTMLInputElement) || !input.matches('[data-combobox-input]')) return;
    const root = input.closest('[data-combobox]');
    const results = root?.querySelector('[data-combobox-results]');
    if (root && results && results.children.length === 0) {
      runComboboxLookup(root, input.value.trim(), '');
    } else if (results) {
      results.hidden = false;
    }
  });

  document.addEventListener('keydown', event => {
    if (event.key === 'Escape') {
      closeAllDropdowns();
      closeDrawer();
      for (const list of document.querySelectorAll('[data-combobox-results]:not([hidden])')) {
        list.hidden = true;
      }
      return;
    }
    const target = event.target;
    if (!(target instanceof Element)) return;

    // Dropdown arrow navigation.
    const menu = target.closest('.dropdown__menu');
    if (menu && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
      const items = [...menu.querySelectorAll('.dropdown__item')];
      if (!items.length) return;
      event.preventDefault();
      const idx = items.indexOf(document.activeElement);
      const next = event.key === 'ArrowDown' ? (idx + 1) % items.length : (idx - 1 + items.length) % items.length;
      items[next].focus();
      return;
    }

    // Combobox keyboard navigation.
    const combo = target.closest('[data-combobox]');
    if (combo && (event.key === 'ArrowDown' || event.key === 'ArrowUp' || event.key === 'Enter')) {
      const results = combo.querySelector('[data-combobox-results]');
      if (!results || results.hidden) return;
      const opts = [...results.querySelectorAll('[data-combobox-option]')];
      if (!opts.length) return;
      const curIdx = opts.findIndex(o => o.getAttribute('aria-selected') === 'true');
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        opts.forEach(o => o.setAttribute('aria-selected', 'false'));
        const nextIdx = event.key === 'ArrowDown' ? (curIdx + 1) % opts.length : (curIdx - 1 + opts.length) % opts.length;
        opts[nextIdx].setAttribute('aria-selected', 'true');
        opts[nextIdx].scrollIntoView({ block: 'nearest' });
      } else if (event.key === 'Enter' && curIdx >= 0) {
        event.preventDefault();
        opts[curIdx].click();
      }
    }
  });
})();
