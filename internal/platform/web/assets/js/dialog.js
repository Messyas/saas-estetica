const lastFocusMap = new WeakMap();
const openerKeyMap = new WeakMap();
const dirtyDialogs = new WeakSet();
const dialogPages = new WeakMap();
const dialogRequests = new WeakMap();
let pendingConfirmForm = null;
let pendingDiscardDialog = null;

export function showToast(message, kind) {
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

export function captureOpener(dialog, trigger) {
  if (!dialog || !trigger) return;
  lastFocusMap.set(dialog, trigger);
  const key = trigger.getAttribute?.('data-focus-key');
  if (key) openerKeyMap.set(dialog, key);
  else openerKeyMap.delete(dialog);
}

export function updateDialogTitle(dialog) {
  const body = dialog.querySelector('[data-dialog-body]');
  const heading = body?.querySelector('[data-dialog-title]');
  const titleEl = dialog.querySelector('.dialog__header h2');
  if (heading && titleEl) titleEl.textContent = heading.dataset.dialogTitle;
}

export function focusDialogContent(dialog) {
  const invalid = dialog.querySelector('[data-dialog-body] [aria-invalid="true"]');
  if (invalid) {
    invalid.focus();
    return;
  }
  const current = dialog.querySelector('[data-client-sections] [aria-current="page"]');
  if (current) {
    current.focus();
    return;
  }
  const target = dialog.querySelector('[autofocus], [data-dialog-body] input:not([type="hidden"]):not([disabled]), [data-dialog-body] select:not([disabled]), [data-dialog-body] textarea:not([disabled]), [data-dialog-body] button:not([disabled])');
  if (target) target.focus();
}

export function openDialog(dialog, trigger) {
  if (!dialog || typeof dialog.showModal !== 'function') return;
  if (!dialog.open) {
    if (trigger) captureOpener(dialog, trigger);
    dirtyDialogs.delete(dialog);
    dialog.showModal();
  }
  focusDialogContent(dialog);
}

export function clearDirtyDialog(dialog) {
  if (dialog) dirtyDialogs.delete(dialog);
}

export function forceCloseDialog(dialog) {
  if (!dialog || !dialog.open) return;
  dirtyDialogs.delete(dialog);
  dialog.close();
}

export function requestCloseDialog(dialog) {
  if (!dialog || !dialog.open) return;
  if (dialog.id !== 'confirm-dialog' && dirtyDialogs.has(dialog)) {
    const confirmDlg = document.getElementById('confirm-dialog');
    if (confirmDlg && typeof confirmDlg.showModal === 'function' && !confirmDlg.open) {
      pendingDiscardDialog = dialog;
      pendingConfirmForm = null;
      const title = confirmDlg.querySelector('#confirm-dialog-title');
      const msg = confirmDlg.querySelector('[data-confirm-message]');
      const btn = confirmDlg.querySelector('[data-confirm-accept]');
      if (title) title.textContent = 'Descartar alterações?';
      if (msg) msg.textContent = 'Existem alterações não salvas neste formulário. Deseja fechar mesmo assim?';
      if (btn) btn.textContent = 'Descartar';
      confirmDlg.showModal();
      btn?.focus();
      return;
    }
  }
  forceCloseDialog(dialog);
}

export function closeAllDialogs() {
  for (const id of ['modal-dialog', 'sheet-dialog', 'confirm-dialog']) {
    forceCloseDialog(document.getElementById(id));
  }
}

export function openConfirmForm(form) {
  const dlg = document.getElementById('confirm-dialog');
  if (!dlg || typeof dlg.showModal !== 'function') return false;
  pendingConfirmForm = form;
  pendingDiscardDialog = null;
  const msg = dlg.querySelector('[data-confirm-message]');
  const title = dlg.querySelector('#confirm-dialog-title');
  const btn = dlg.querySelector('[data-confirm-accept]');
  if (title) title.textContent = form.dataset.confirmTitle || 'Confirmar ação';
  if (msg) msg.textContent = form.dataset.confirm || 'Deseja continuar?';
  if (btn) btn.textContent = form.dataset.confirmLabel || 'Confirmar';
  captureOpener(dlg, form.querySelector('button[type="submit"], button') || document.activeElement);
  dlg.showModal();
  dlg.querySelector('[data-dialog-close]')?.focus();
  return true;
}

export function acceptConfirm() {
  const confirmDlg = document.getElementById('confirm-dialog');
  if (pendingDiscardDialog) {
    const target = pendingDiscardDialog;
    pendingDiscardDialog = null;
    forceCloseDialog(confirmDlg);
    forceCloseDialog(target);
    return;
  }
  if (pendingConfirmForm) {
    const form = pendingConfirmForm;
    pendingConfirmForm = null;
    forceCloseDialog(confirmDlg);
    form.dataset.confirmed = '1';
    if (typeof form.requestSubmit === 'function') form.requestSubmit();
    else form.submit();
  }
}

export function bindDialogEvents() {
  // Capture opener BEFORE HTMX initiates the request (never overwritten on validation swap).
  document.addEventListener('htmx:beforeRequest', event => {
    const elt = event.detail?.elt;
    const target = event.detail?.target;
    if (elt && target && target.matches?.('[data-dialog-body]')) {
      const dialog = target.closest('dialog');
      if (dialog && !dialog.open) captureOpener(dialog, elt);
      if (dialog && event.detail.requestConfig?.verb === 'get') {
        const path = event.detail.pathInfo?.requestPath || event.detail.requestConfig.path;
        if (path && (!dialog.open || (elt.closest('dialog') === dialog && !elt.closest('[data-client-sections]')))) {
          dialogRequests.set(event.detail.xhr, { dialog, path, nested: dialog.open });
        }
      }
    }
  });

  document.addEventListener('htmx:afterSwap', event => {
    const request = dialogRequests.get(event.detail?.xhr);
    if (!request || event.detail.xhr.status >= 400) return;
    const { dialog, path, nested } = request;
    const pages = nested ? (dialogPages.get(dialog) || []) : [];
    pages.push(path);
    dialogPages.set(dialog, pages);
    const back = dialog.querySelector('[data-dialog-back]');
    if (back) back.hidden = pages.length < 2;
  });

  document.addEventListener('click', event => {
    const back = event.target.closest?.('[data-dialog-back]');
    const dialog = back?.closest('dialog');
    const pages = dialog && dialogPages.get(dialog);
    if (!pages || pages.length < 2) return;
    if (dirtyDialogs.has(dialog) && !window.confirm('Descartar alterações não salvas?')) return;
    dirtyDialogs.delete(dialog);
    pages.pop();
    const previous = pages.pop();
    window.htmx.ajax('GET', previous, { source: back, target: dialog.querySelector('[data-dialog-body]'), swap: 'innerHTML' });
  });

  // Replacing the sheet body discards the edit form, just like closing it.
  document.addEventListener('click', event => {
    const link = event.target.closest?.('[data-discard-section] a');
    const dialog = link?.closest('dialog');
    if (!dialog || !dirtyDialogs.has(dialog) || event.ctrlKey || event.metaKey || event.shiftKey) return;
    if (!window.confirm(link.closest('[data-discard-section]').dataset.discardSection)) {
      event.preventDefault();
      event.stopPropagation();
    }
  }, true);

  // Track dirty form state inside overlays.
  for (const evName of ['input', 'change']) {
    document.addEventListener(evName, event => {
      const el = event.target;
      if (!(el instanceof Element)) return;
      const dlg = el.closest('dialog');
      if (dlg && dlg.id !== 'confirm-dialog' && el.closest('form')) {
        dirtyDialogs.add(dlg);
      }
    });
  }

  // Unify native Escape cancel through the same discard policy.
  document.addEventListener('cancel', event => {
    const dlg = event.target;
    if (!(dlg instanceof HTMLDialogElement)) return;
    if (dlg.id !== 'confirm-dialog' && dirtyDialogs.has(dlg)) {
      event.preventDefault();
      requestCloseDialog(dlg);
    }
  }, true);

  // Restore focus to opener (or stable data-focus-key / list heading fallback if removed by filter).
  document.addEventListener('close', event => {
    const dialog = event.target;
    if (!(dialog instanceof HTMLDialogElement)) return;
    dirtyDialogs.delete(dialog);
    dialogPages.delete(dialog);
    const back = dialog.querySelector('[data-dialog-back]');
    if (back) back.hidden = true;
    if (dialog.id === 'confirm-dialog') {
      pendingConfirmForm = null;
      pendingDiscardDialog = null;
      return;
    }
    const key = openerKeyMap.get(dialog);
    let opener = key ? document.querySelector(`[data-focus-key="${CSS.escape(key)}"]`) : null;
    if (!opener) opener = lastFocusMap.get(dialog);
    if (opener && opener.isConnected && typeof opener.focus === 'function') {
      opener.focus();
      return;
    }
    const fallback = document.querySelector('[data-list-heading], main h1');
    if (fallback && typeof fallback.focus === 'function') {
      if (!fallback.hasAttribute('tabindex')) fallback.setAttribute('tabindex', '-1');
      fallback.focus();
    }
  }, true);

  // Handle server HX-Trigger / HX-Trigger-After-Swap events.
  document.addEventListener('closeOverlay', closeAllDialogs);
  document.addEventListener('showToast', event => {
    const d = event.detail || {};
    showToast(d.message || d.value || '', d.kind || 'success');
  });
}
