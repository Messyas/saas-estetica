// Lightweight keyboard command palette navigating strictly to authorized server-rendered links.
let activeIdx = 0;
let currentItems = [];

function normalize(str) {
  return (str || '').toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').trim();
}

function collectCommands() {
  const list = [];
  const seen = new Set();
  for (const link of document.querySelectorAll('#side a[href]')) {
    const href = link.getAttribute('href');
    if (!href || href.startsWith('#') || seen.has(href)) continue;
    seen.add(href);
    const label = (link.querySelector('.sidebar__text')?.textContent || link.textContent || '').trim();
    const group = link.closest('.sidebar__group')?.querySelector('.sidebar__group-label')?.textContent?.trim() || 'Navegação';
    if (label) list.push({ label, href, group, kind: 'nav' });
  }
  const themeBtn = document.getElementById('theme');
  if (themeBtn) {
    list.push({ label: 'Alternar tema claro / escuro', group: 'Preferências', kind: 'theme' });
  }
  return list;
}

function renderList(dialog, query) {
  const container = dialog.querySelector('[data-cmd-list]');
  if (!container) return;
  const q = normalize(query);
  const all = collectCommands();
  currentItems = q ? all.filter(it => normalize(`${it.label} ${it.group}`).includes(q)) : all;
  activeIdx = 0;
  container.textContent = '';

  const input = dialog.querySelector('[data-cmd-input]');
  input?.removeAttribute('aria-activedescendant');
  if (!currentItems.length) {
    const empty = document.createElement('div');
    empty.className = 'command__empty';
    empty.textContent = 'Nenhum atalho encontrado.';
    container.appendChild(empty);
    return;
  }

  let lastGroup = '';
  currentItems.forEach((item, idx) => {
    if (item.group !== lastGroup) {
      const grp = document.createElement('div');
      grp.className = 'command__group';
      grp.textContent = item.group;
      container.appendChild(grp);
      lastGroup = item.group;
    }
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'command__item';
    btn.setAttribute('role', 'option');
    btn.setAttribute('aria-selected', String(idx === 0));
    btn.id = 'cmd-option-' + idx;
    btn.tabIndex = -1;
    if (idx === 0) input?.setAttribute('aria-activedescendant', btn.id);
    btn.dataset.cmdIndex = String(idx);
    const span = document.createElement('span');
    span.textContent = item.label;
    btn.appendChild(span);
    const hint = document.createElement('kbd');
    hint.textContent = item.kind === 'nav' ? 'Ir' : 'Ação';
    btn.appendChild(hint);
    container.appendChild(btn);
  });
}

function syncSelection(dialog) {
  const items = [...dialog.querySelectorAll('.command__item')];
  items.forEach((el, idx) => {
    const sel = idx === activeIdx;
    el.setAttribute('aria-selected', String(sel));
    if (sel) dialog.querySelector('[data-cmd-input]')?.setAttribute('aria-activedescendant', el.id);
    if (sel) el.scrollIntoView({ block: 'nearest' });
  });
}

function runItem(dialog, idx) {
  const item = currentItems[idx];
  if (!item) return;
  dialog.close();
  if (item.kind === 'theme') {
    document.getElementById('theme')?.click();
    return;
  }
  if (item.href) {
    window.location.assign(item.href);
  }
}

export function openCommandPalette() {
  const dialog = document.getElementById('command-dialog');
  if (!(dialog instanceof HTMLDialogElement)) return;
  const input = dialog.querySelector('[data-cmd-input]');
  if (input) input.value = '';
  renderList(dialog, '');
  if (!dialog.open) dialog.showModal();
  input?.focus();
}

export function bindCommandPalette() {
  document.addEventListener('keydown', event => {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
      const dialog = document.getElementById('command-dialog');
      if (!dialog || document.querySelector('dialog[open]:not(#command-dialog), #side[data-drawer-open]')) return;
      event.preventDefault();
      if (dialog.open) dialog.close();
      else openCommandPalette();
      return;
    }
    const dialog = document.getElementById('command-dialog');
    if (!(dialog instanceof HTMLDialogElement) || !dialog.open) return;
    if (event.key === 'ArrowDown' && currentItems.length) {
      event.preventDefault();
      activeIdx = (activeIdx + 1) % currentItems.length;
      syncSelection(dialog);
    } else if (event.key === 'ArrowUp' && currentItems.length) {
      event.preventDefault();
      activeIdx = (activeIdx - 1 + currentItems.length) % currentItems.length;
      syncSelection(dialog);
    } else if (event.key === 'Enter' && currentItems.length) {
      event.preventDefault();
      runItem(dialog, activeIdx);
    }
  });

  document.addEventListener('input', event => {
    const input = event.target;
    if (!(input instanceof HTMLInputElement) || !input.matches('[data-cmd-input]')) return;
    const dialog = input.closest('dialog');
    if (dialog) renderList(dialog, input.value);
  });

  document.addEventListener('click', event => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    if (target.closest('#cmd-trigger')) {
      openCommandPalette();
      return;
    }
    const item = target.closest('.command__item');
    if (item) {
      const dialog = item.closest('dialog');
      const idx = parseInt(item.dataset.cmdIndex || '0', 10);
      if (dialog) runItem(dialog, idx);
    }
  });
}
