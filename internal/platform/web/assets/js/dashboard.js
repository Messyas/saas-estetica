export function bindDashboardVisibility() {
  document.addEventListener('htmx:beforeRequest', event => {
    const elt = event.detail?.elt;
    if (elt && elt.matches?.('[data-summary-poll]') && document.hidden) {
      event.preventDefault();
    }
  });

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) return;
    const summary = document.querySelector('[data-summary-poll][data-poll="true"]');
    if (summary && summary.id && summary.dataset.refreshUrl && window.htmx) {
      window.htmx.ajax('GET', summary.dataset.refreshUrl, {
        target: '#' + summary.id,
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
