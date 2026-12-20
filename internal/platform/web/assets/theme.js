(() => {
  const root = document.documentElement;
  const preference = matchMedia('(prefers-color-scheme: dark)');
  let selected;
  try {
    selected = localStorage.getItem('studio-theme');
  } catch (error) {
    reportStorageFailure('theme.read_preference', error);
  }

  function reportStorageFailure(operation, error) {
    // Storage restrictions are recoverable. Keep the theme in memory for this page.
    console.warn('theme_storage_unavailable', {
      error_code: 'THEME_STORAGE_UNAVAILABLE',
      operation,
      cause_type: error instanceof Error ? error.name : typeof error
    });
  }

  function syncLayout() {
    root.dataset.theme = (selected === 'light' || selected === 'dark' ? selected : null) || (preference.matches ? 'dark' : 'light');
    const theme = document.getElementById('theme');
    if (!theme) return;
    theme.textContent = root.dataset.theme === 'dark' ? theme.dataset.lightLabel : theme.dataset.darkLabel;
    for (const id of ['theme', 'toggle', 'filter-label']) {
      const control = document.getElementById(id);
      if (control) control.hidden = false;
    }
  }

  function filterRows(filter) {
    let matches = 0;
    for (const row of document.querySelectorAll('.schedule tbody tr')) {
      const state = row.querySelector('[data-state]').dataset.state;
      row.hidden = Boolean(filter.value && state !== filter.value);
      if (!row.hidden) matches++;
    }
    document.getElementById('empty').hidden = matches > 0;
  }

  syncLayout();
  preference.addEventListener('change', syncLayout);
  document.addEventListener('DOMContentLoaded', syncLayout);
  document.addEventListener('htmx:afterSwap', syncLayout);
  document.addEventListener('click', event => {
    const button = event.target.closest('button');
    if (!button) return;
    if (button.id === 'theme') {
      selected = root.dataset.theme === 'dark' ? 'light' : 'dark';
      syncLayout();
      try {
        localStorage.setItem('studio-theme', selected);
      } catch (error) {
        reportStorageFailure('theme.write_preference', error);
      }
    }
    if (button.id === 'toggle') {
      const side = document.getElementById('side');
      side.hidden = !side.hidden;
      button.setAttribute('aria-expanded', String(!side.hidden));
    }
    if (button.id === 'clear') {
      const filter = document.getElementById('filter');
      filter.value = '';
      filterRows(filter);
      filter.focus();
    }
  });
  document.addEventListener('change', event => {
    if (event.target.id === 'filter') filterRows(event.target);
  });
})();
