export function bindDashboardVisibility() {
  document.addEventListener('htmx:beforeRequest', event => {
    const elt = event.detail?.elt;
    if (elt && elt.matches?.('[data-summary-poll]') && document.hidden) {
      event.preventDefault();
    }
  });

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) return;
    const summary = document.getElementById('dashboard-summary');
    if (summary && summary.dataset.poll === 'true' && summary.dataset.refreshUrl && window.htmx) {
      window.htmx.ajax('GET', summary.dataset.refreshUrl, {
        target: '#dashboard-summary',
        swap: 'outerHTML'
      });
    }
  });

  document.addEventListener('htmx:responseError', event => {
    const elt = event.detail?.elt;
    if (!elt?.matches?.('[data-summary-poll]')) return;
    const retry = elt.querySelector('[data-summary-retry]');
    if (retry) retry.hidden = false;
  });
}
