const instances = new WeakMap();

export function initCombobox(root) {
  if (!root || instances.has(root)) return;
  const fallback = root.querySelector('[data-fallback]');
  const fallbackSelect = fallback?.querySelector('select[name="client_id"]');
  const enhanced = root.querySelector('[data-enhanced]');
  const input = enhanced?.querySelector('[data-combobox-input]');
  const hidden = enhanced?.querySelector('[data-combobox-value]');
  const results = enhanced?.querySelector('[data-combobox-results]');
  const status = enhanced?.querySelector('[data-combobox-status]');
  const moreBtn = enhanced?.querySelector('[data-combobox-more]');
  if (!enhanced || !input || !hidden || !results) return;

  // Preserve preselected value from fallback select before disabling fallback.
  if (fallbackSelect && fallbackSelect.value) {
    hidden.value = fallbackSelect.value;
    const selOpt = fallbackSelect.selectedOptions?.[0];
    if (selOpt) input.value = selOpt.textContent?.trim() || '';
  }

  // Activate enhanced controls and disable fallback so strictly ONE client_id submits.
  enhanced.hidden = false;
  input.disabled = false;
  hidden.disabled = false;
  if (fallbackSelect) fallbackSelect.disabled = true;
  if (fallback) fallback.hidden = true;

  let revision = 0;
  let timer = 0;
  let request = null;
  let activeIndex = -1;
  let nextCursor = '';
  let loadingMore = false;
  const url = root.dataset.lookupUrl || '/clients/lookup';
  const prefix = root.dataset.prefix || 'cb';

  function announce(text) {
    if (status) status.textContent = text || '';
  }

  function closeList() {
    results.hidden = true;
    input.setAttribute('aria-expanded', 'false');
    input.setAttribute('aria-activedescendant', '');
    activeIndex = -1;
    if (moreBtn) moreBtn.hidden = true;
  }

  function invalidate() {
    revision += 1;
    if (timer) {
      window.clearTimeout(timer);
      timer = 0;
    }
    if (request) {
      request.abort();
      request = null;
    }
    loadingMore = false;
    closeList();
  }

  function getOptions() {
    return [...results.querySelectorAll('[data-combobox-option]')];
  }

  function setActive(idx) {
    const opts = getOptions();
    opts.forEach(o => o.setAttribute('aria-selected', 'false'));
    if (idx < 0 || idx >= opts.length) {
      activeIndex = -1;
      input.setAttribute('aria-activedescendant', '');
      return;
    }
    activeIndex = idx;
    const opt = opts[idx];
    opt.setAttribute('aria-selected', 'true');
    input.setAttribute('aria-activedescendant', opt.id || '');
    opt.scrollIntoView({ block: 'nearest' });
  }

  function renderHtml(html, append) {
    const tpl = document.createElement('template');
    tpl.innerHTML = html;
    const meta = tpl.content.querySelector('[data-lookup-meta]');
    nextCursor = meta?.dataset.nextCursor || '';
    if (meta) meta.remove();

    if (!append) results.innerHTML = '';
    results.append(tpl.content);

    const opts = getOptions();
    results.hidden = false;
    input.setAttribute('aria-expanded', 'true');
    if (moreBtn) {
      moreBtn.hidden = !nextCursor;
      moreBtn.disabled = false;
      moreBtn.dataset.cursor = nextCursor;
    }
    announce(opts.length ? `${opts.length} cliente(s) exibido(s).` : 'Nenhum cliente encontrado.');
  }

  async function runLookup(query, cursor, append) {
    const current = append ? revision : ++revision;
    if (!append && request) request.abort();
    const controller = new AbortController();
    request = controller;
    if (append) {
      loadingMore = true;
      if (moreBtn) moreBtn.disabled = true;
    } else {
      results.hidden = false;
      input.setAttribute('aria-expanded', 'true');
      results.innerHTML = '<div class="combobox__empty">Buscando clientes...</div>';
      if (moreBtn) moreBtn.hidden = true;
    }

    const body = new URLSearchParams();
    body.set('q', query);
    body.set('prefix', prefix);
    if (cursor) body.set('after', cursor);

    try {
      const res = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
        body: body.toString(),
        signal: controller.signal,
        credentials: 'same-origin'
      });
      if (res.status === 401) {
        window.location.assign('/login');
        return;
      }
      if (!res.ok) throw new Error('lookup_failed');
      const html = await res.text();
      if (current === revision && input.isConnected) {
        renderHtml(html, append);
      }
    } catch (error) {
      if (error?.name === 'AbortError' || current !== revision) return;
      if (!append) results.innerHTML = '<div class="combobox__empty">Não foi possível buscar agora.</div>';
      if (moreBtn) moreBtn.disabled = false;
      announce('Erro ao buscar clientes. Tente novamente.');
    } finally {
      if (current === revision) {
        request = null;
        loadingMore = false;
      }
    }
  }

  function selectOption(opt) {
    const id = opt.dataset.value || '';
    const label = opt.dataset.label || '';
    invalidate();
    input.value = label;
    hidden.value = id;
    input.setCustomValidity('');
    announce(`Selecionado: ${label}`);
    input.focus();
  }

  function onInput() {
    invalidate();
    hidden.value = '';
    input.setCustomValidity('Selecione um cliente da lista.');
    const query = input.value.trim();
    const expectedRev = revision;
    timer = window.setTimeout(() => {
      if (expectedRev === revision && input.isConnected) {
        runLookup(query, '', false);
      }
    }, 300);
  }

  function onFocus() {
    if (!results.hidden) return;
    if (results.children.length === 0) {
      runLookup(input.value.trim(), '', false);
    } else {
      results.hidden = false;
      input.setAttribute('aria-expanded', 'true');
    }
  }

  function onKeydown(event) {
    if (event.key === 'Escape') {
      if (!results.hidden) {
        event.preventDefault();
        event.stopPropagation();
        closeList();
      }
      return;
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      if (results.hidden) {
        runLookup(input.value.trim(), '', false);
        return;
      }
      const opts = getOptions();
      if (!opts.length) return;
      event.preventDefault();
      const next = event.key === 'ArrowDown'
        ? (activeIndex + 1) % opts.length
        : (activeIndex <= 0 ? opts.length - 1 : activeIndex - 1);
      setActive(next);
      return;
    }
    if (event.key === 'Enter' && !results.hidden && activeIndex >= 0) {
      const opts = getOptions();
      if (opts[activeIndex]) {
        event.preventDefault();
        selectOption(opts[activeIndex]);
      }
    }
  }

  function onResultClick(event) {
    const opt = event.target.closest?.('[data-combobox-option]');
    if (opt) selectOption(opt);
  }

  function onMoreClick() {
    if (loadingMore || !nextCursor) return;
    runLookup(input.value.trim(), nextCursor, true);
  }

  function onFormReset() {
    invalidate();
    hidden.value = '';
    input.setCustomValidity('');
  }

  const form = root.closest('form');
  input.addEventListener('input', onInput);
  input.addEventListener('focus', onFocus);
  input.addEventListener('keydown', onKeydown);
  results.addEventListener('click', onResultClick);
  if (moreBtn) moreBtn.addEventListener('click', onMoreClick);
  if (form) form.addEventListener('reset', onFormReset);

  if (hidden.value) input.setCustomValidity('');

  instances.set(root, {
    close: closeList,
    destroy() {
      invalidate();
      input.removeEventListener('input', onInput);
      input.removeEventListener('focus', onFocus);
      input.removeEventListener('keydown', onKeydown);
      results.removeEventListener('click', onResultClick);
      if (moreBtn) moreBtn.removeEventListener('click', onMoreClick);
      if (form) form.removeEventListener('reset', onFormReset);
      instances.delete(root);
    }
  });
}

export function initAllComboboxes(scope = document) {
  for (const el of scope.querySelectorAll('[data-combobox]')) {
    initCombobox(el);
  }
}

export function closeComboboxesOutside(target) {
  for (const el of document.querySelectorAll('[data-combobox]')) {
    if (!target.closest?.('[data-combobox]') || el !== target.closest('[data-combobox]')) {
      instances.get(el)?.close();
    }
  }
}

export function cleanupComboboxesIn(node) {
  if (!node || node.nodeType !== 1) return;
  if (node.matches?.('[data-combobox]')) instances.get(node)?.destroy();
  for (const el of node.querySelectorAll?.('[data-combobox]') || []) {
    instances.get(el)?.destroy();
  }
}
