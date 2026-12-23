import '/assets/js/agenda.js';
import {
  acceptConfirm,
  bindDialogEvents,
  clearDirtyDialog,
  closeAllDialogs,
  focusDialogContent,
  openConfirmForm,
  openDialog,
  requestCloseDialog,
  showToast,
  updateDialogTitle
} from '/assets/js/dialog.js';
import {
  cleanupComboboxesIn,
  closeComboboxesOutside,
  initAllComboboxes
} from '/assets/js/combobox.js';
import { bindDashboardVisibility } from '/assets/js/dashboard.js';
import { bindCommandPalette } from '/assets/js/command.js';

const compact = window.matchMedia('(max-width: 54rem)');
let drawerTrigger;
const SIDEBAR_KEY = 'studio-sidebar-collapsed';
let sidebarCollapsed = readCollapsed();

function isMobile() {
  return compact.matches;
}

function readCollapsed() {
  try {
    return localStorage.getItem(SIDEBAR_KEY) === '1';
  } catch {
    return false;
  }
}

function writeCollapsed(val) {
  sidebarCollapsed = val;
  try {
    localStorage.setItem(SIDEBAR_KEY, val ? '1' : '0');
  } catch {
    // Storage restricted; keep state in memory only.
  }
}

function syncShell() {
  const shell = document.getElementById('shell');
  const side = document.getElementById('side');
  const toggle = document.getElementById('toggle');
  const mobile = isMobile();
  const drawerOpen = mobile && side?.hasAttribute('data-drawer-open') === true;
  if (side) side.inert = mobile && !drawerOpen;
  if (shell && !shell.classList.contains('shell--auth')) {
    const collapsed = !mobile && sidebarCollapsed;
    document.documentElement.toggleAttribute('data-sidebar-collapsed', collapsed);
    shell.classList.toggle('shell--collapsed', collapsed);
    if (toggle) {
      toggle.hidden = false;
      toggle.setAttribute('aria-expanded', String(mobile ? drawerOpen : !collapsed));
    }
  }
  const theme = document.getElementById('theme');
  if (theme) theme.hidden = false;
}

function closeDrawer(restoreFocus = true) {
  if (!drawerTrigger) return;
  for (const el of document.querySelectorAll('#shell > .workspace, #shell > .mobile-nav')) {
    el.inert = false;
  }
  const side = document.getElementById('side');
  const backdrop = document.getElementById('drawer-backdrop');
  const toggle = document.getElementById('toggle');
  const more = document.getElementById('mobile-more');
  if (side) {
    side.inert = isMobile();
    side.removeAttribute('data-drawer-open');
  }
  if (backdrop) backdrop.hidden = true;
  if (toggle && isMobile()) toggle.setAttribute('aria-expanded', 'false');
  if (more) more.setAttribute('aria-expanded', 'false');
  if (restoreFocus && drawerTrigger.isConnected) drawerTrigger.focus();
  drawerTrigger = undefined;
}

function openDrawer(trigger) {
  const side = document.getElementById('side');
  const backdrop = document.getElementById('drawer-backdrop');
  const toggle = document.getElementById('toggle');
  const more = document.getElementById('mobile-more');
  if (!side) return;
  drawerTrigger = trigger;
  side.inert = false;
  side.setAttribute('data-drawer-open', 'true');
  for (const el of document.querySelectorAll('#shell > .workspace, #shell > .mobile-nav')) {
    el.inert = true;
  }
  if (backdrop) backdrop.hidden = false;
  if (toggle) toggle.setAttribute('aria-expanded', 'true');
  if (more) more.setAttribute('aria-expanded', 'true');
  side.querySelector('a, button')?.focus({ preventScroll: true });
}

function closeAllDropdowns(except) {
  for (const menu of document.querySelectorAll('.dropdown__menu:not([hidden])')) {
    if (except && menu === except) continue;
    menu.hidden = true;
    const btn = menu.closest('[data-dropdown]')?.querySelector('[data-dropdown-toggle]');
    if (btn) btn.setAttribute('aria-expanded', 'false');
  }
}

function suggestEndTime(form) {
  if (!form) return;
  const svc = form.querySelector('select[name="service_id"]');
  const start = form.querySelector('input[name="start_time"]');
  const end = form.querySelector('input[name="end_time"]');
  if (!svc || !start || !end || !start.value) return;
  const mins = parseInt(svc.selectedOptions?.[0]?.dataset.duration || '0', 10);
  if (!mins || mins <= 0) return;
  const [h, m] = start.value.split(':').map(n => parseInt(n, 10));
  if (Number.isNaN(h) || Number.isNaN(m)) return;
  const total = h * 60 + m + mins;
  if (total >= 1440) { end.value = ''; return; }
  const eh = String(Math.floor(total / 60) % 24).padStart(2, '0');
  const em = String(total % 60).padStart(2, '0');
  end.value = `${eh}:${em}`;
}

compact.addEventListener('change', () => {
  const wasOpen = !!drawerTrigger;
  closeDrawer(false);
  syncShell();
  if (wasOpen) document.getElementById('toggle')?.focus();
});

function boot() {
  document.documentElement.dataset.shellReady = 'true';
  syncShell();
  initAllComboboxes(document);
  enhanceTemporalFields(document);
}

const temporalPickerLabels = { date: 'Escolher data', month: 'Escolher mês', time: 'Escolher horário' };

function enhanceTemporalFields(scope) {
  if (!window.HTMLDialogElement?.prototype.showModal) return;
  for (const field of scope.querySelectorAll('input:is([type=date],[type=month],[type=time])')) {
    const label = field.closest('label.field');
    if (!label || field.disabled || field.readOnly || label.parentElement.matches('.temporal-field')) continue;
    const type = field.getAttribute('type');
    const wrapper = document.createElement('div');
    wrapper.className = 'temporal-field';
    const trigger = document.createElement('button');
    trigger.type = 'button';
    trigger.className = 'temporal-field__trigger';
    trigger.dataset.picker = type;
    trigger.setAttribute('aria-label', temporalPickerLabels[type] + ': ' + label.textContent.trim());
    trigger.setAttribute('aria-haspopup', 'dialog');
    label.before(wrapper);
    wrapper.append(label, trigger);
    field.addEventListener('click', event => {
      if (!trigger.isConnected) return;
      event.preventDefault();
      trigger.click();
    });
    trigger.addEventListener('click', async () => {
      trigger.disabled = true;
      try {
        const { openTemporalPicker } = await import('/assets/js/temporal-picker.js');
        trigger.disabled = false;
        if (trigger.isConnected) openTemporalPicker(field, trigger);
      } catch (error) {
        console.warn('temporal_picker_unavailable', { error_type: error?.name });
        wrapper.replaceWith(label);
        field.focus();
        showToast('Use o campo para informar o valor.', 'error');
      }
    });
  }
}

bindDialogEvents();
bindDashboardVisibility();
bindCommandPalette();

document.addEventListener('DOMContentLoaded', boot);

document.addEventListener('htmx:beforeCleanupElement', event => {
  cleanupComboboxesIn(event.detail?.elt);
});

document.addEventListener('htmx:beforeProcessNode', event => {
  if (event.detail?.elt?.id === 'shell') syncShell();
});

document.addEventListener('htmx:afterSwap', event => {
  if (event.detail?.elt?.id === 'shell') {
    closeDrawer(false);
    syncShell();
  }
  const target = event.detail?.target;
  if (target) initAllComboboxes(target);
  else initAllComboboxes(document);
  enhanceTemporalFields(target || document);
  if (target && target.matches?.('[data-dialog-body]')) {
    const dialog = target.closest('dialog');
    if (dialog) {
      const xhr = event.detail?.xhr;
      if (xhr && xhr.status < 400 && xhr.getResponseHeader('X-Error-Fragment') !== '1') {
        clearDirtyDialog(dialog);
      }
      updateDialogTitle(dialog);
      openDialog(dialog, null);
    }
  }
});

// Allow 400/409/422 validation swaps ONLY into known dialog/form error targets.
document.addEventListener('htmx:beforeSwap', event => {
  const xhr = event.detail?.xhr;
  if (!xhr) return;
  const status = xhr.status;
  const target = event.detail?.target;
  if (status === 400 || status === 409 || status === 422) {
    const isDialog = Boolean(target?.closest('dialog'));
    const allowsInline = target?.dataset.swapErrors === 'true';
    const isFragment = xhr.getResponseHeader('X-Error-Fragment') === '1';
    if ((isDialog || allowsInline) && isFragment) {
      event.detail.shouldSwap = true;
      event.detail.isError = false;
      return;
    }
    if (isDialog) {
      event.detail.shouldSwap = false;
      showToast('Não foi possível salvar. Revise os dados e tente novamente.', 'error');
      return;
    }
  } else if (status >= 500) {
    event.detail.shouldSwap = false;
    showToast('Não foi possível concluir a operação. Tente novamente.', 'error');
  }
});

document.addEventListener('htmx:afterSettle', event => {
  if (event.detail?.elt?.id === 'shell') {
    const heading = event.detail.elt.querySelector('.workspace__body h1');
    if (heading) {
      heading.tabIndex = -1;
      heading.focus({ preventScroll: true });
    }
  }
  const dlg = event.detail?.target?.closest?.('dialog');
  if (dlg && dlg.open) focusDialogContent(dlg);
});

document.addEventListener('htmx:historyRestore', () => {
  closeDrawer(false);
  syncShell();
});

document.addEventListener('htmx:sendError', () => {
  showToast('Falha de conexão. Verifique sua rede e tente novamente.', 'error');
});

document.addEventListener('submit', event => {
  const form = event.target;
  if (!(form instanceof HTMLFormElement)) return;
  if (form.dataset.confirm && form.dataset.confirmed !== '1') {
    if (openConfirmForm(form)) {
      event.preventDefault();
      event.stopImmediatePropagation();
      return;
    }
  }
  delete form.dataset.confirmed;
  if (form.method.toLowerCase() === 'post' && !form.hasAttribute('hx-post')) {
    const btn = form.querySelector('button[type="submit"]');
    if (btn && btn.disabled) {
      event.preventDefault();
      return;
    }
    if (btn) window.setTimeout(() => { btn.disabled = true; }, 0);
  }
}, true);

document.addEventListener('change', event => {
  const el = event.target;
  if (!(el instanceof Element)) return;
  if (el.matches('select[name="service_id"], input[name="start_time"]')) {
    suggestEndTime(el.closest('form'));
  }
});

document.addEventListener('click', event => {
  const target = event.target;
  if (!(target instanceof Element)) return;

  if (target instanceof HTMLDialogElement && target.open && target.id !== 'confirm-dialog') {
    requestCloseDialog(target);
    return;
  }

  const closeBtn = target.closest('[data-dialog-close]');
  if (closeBtn) {
    requestCloseDialog(closeBtn.closest('dialog'));
    return;
  }

  if (target.closest('[data-confirm-accept]')) {
    acceptConfirm();
    return;
  }

  if (target.id === 'drawer-backdrop' || target.closest('[data-close-nav]')) {
    closeDrawer();
    return;
  }

  if (target.closest('#toggle')) {
    if (isMobile()) {
      const side = document.getElementById('side');
      if (side?.getAttribute('data-drawer-open') === 'true') closeDrawer();
      else openDrawer(target.closest('#toggle, #mobile-more'));
    } else {
      const shell = document.getElementById('shell');
      if (!shell) return;
      const next = !sidebarCollapsed;
      shell.classList.toggle('shell--collapsed', next);
      document.documentElement.toggleAttribute('data-sidebar-collapsed', next);
      writeCollapsed(next);
      document.getElementById('toggle')?.setAttribute('aria-expanded', String(!next));
    }
    return;
  }

  if (target.closest('#mobile-more')) {
    const side = document.getElementById('side');
    if (side?.getAttribute('data-drawer-open') === 'true') closeDrawer();
    else openDrawer(target.closest('#toggle, #mobile-more'));
    return;
  }

  const insertBtn = target.closest('[data-insert-token]');
  if (insertBtn) {
    const token = insertBtn.dataset.insertToken || '';
    const sel = insertBtn.dataset.insertTarget || '';
    const field = sel ? document.querySelector(sel) : null;
    if (field instanceof HTMLTextAreaElement && token) {
      const start = field.selectionStart ?? field.value.length;
      const end = field.selectionEnd ?? field.value.length;
      field.value = field.value.slice(0, start) + token + field.value.slice(end);
      const caret = start + token.length;
      field.focus();
      field.setSelectionRange(caret, caret);
      field.dispatchEvent(new Event('input', { bubbles: true }));
    }
    return;
  }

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
  if (!target.closest('.dropdown__menu')) closeAllDropdowns();

  closeComboboxesOutside(target);

  if (isMobile() && target.closest('#side a')) closeDrawer();
});

document.addEventListener('keydown', event => {
  if (event.key === 'Escape') {
    closeAllDropdowns();
    closeDrawer();
    return;
  }
  if (event.key === 'Tab' && drawerTrigger) {
    const side = document.querySelector('#side[data-drawer-open]');
    if (!side) return;
    const controls = [...side.querySelectorAll('a[href], button:enabled, summary')]
      .filter(control => control.getClientRects().length);
    const first = controls[0];
    const last = controls.at(-1);
    const active = document.activeElement;
    if (first && (!side.contains(active) || active === (event.shiftKey ? first : last))) {
      event.preventDefault();
      (event.shiftKey ? last : first).focus();
    }
    return;
  }
  const target = event.target;
  if (!(target instanceof Element)) return;
  const menu = target.closest('.dropdown__menu');
  if (menu && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
    const items = [...menu.querySelectorAll('.dropdown__item')];
    if (!items.length) return;
    event.preventDefault();
    const idx = items.indexOf(document.activeElement);
    const next = event.key === 'ArrowDown' ? (idx + 1) % items.length : (idx - 1 + items.length) % items.length;
    items[next].focus();
  }
});

// Expose closeAllDialogs only for debugging sanity checks if needed.
window.addEventListener('pagehide', closeAllDialogs);
