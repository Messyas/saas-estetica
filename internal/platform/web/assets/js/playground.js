// Route-scoped playground controller for /_dev/components (local development only).
import { openDialog, showToast } from '/assets/js/dialog.js';

function applyFilter() {
  const search = (document.getElementById('pg-search')?.value || '').trim().toLowerCase();
  const activeTab = document.querySelector('[data-pg-tab][aria-selected="true"]')?.dataset.pgTab || 'all';
  let visible = 0;
  for (const section of document.querySelectorAll('[data-pg-section]')) {
    const cat = section.dataset.pgCat || '';
    const text = (section.dataset.pgKeywords || section.textContent || '').toLowerCase();
    const ok = (activeTab === 'all' || cat === activeTab) && (!search || text.includes(search));
    section.hidden = !ok;
    if (ok) visible++;
  }
  const empty = document.getElementById('pg-empty');
  if (empty) empty.hidden = visible > 0;
}

document.addEventListener('input', event => {
  if (event.target instanceof Element && event.target.id === 'pg-search') applyFilter();
});

document.addEventListener('click', event => {
  const target = event.target;
  if (!(target instanceof Element)) return;

  const tab = target.closest('[data-pg-tab]');
  if (tab) {
    for (const el of document.querySelectorAll('[data-pg-tab]')) {
      el.setAttribute('aria-selected', String(el === tab));
    }
    applyFilter();
    return;
  }

  const demoToast = target.closest('[data-pg-toast]');
  if (demoToast) {
    showToast(demoToast.dataset.pgToast || 'Ação concluída.', demoToast.dataset.pgToastTone || 'success');
    return;
  }

  const demoDialog = target.closest('[data-pg-dialog]');
  if (demoDialog) {
    const kind = demoDialog.dataset.pgDialog;
    const dlg = document.getElementById(kind === 'sheet' ? 'sheet-dialog' : 'modal-dialog');
    if (dlg instanceof HTMLDialogElement) {
      const title = dlg.querySelector('h2');
      const body = dlg.querySelector('[data-dialog-body]');
      if (title) title.textContent = kind === 'sheet' ? 'Exemplo de ficha lateral' : 'Exemplo de modal';
      if (body) {
        body.textContent = '';
        const p = document.createElement('p');
        p.textContent = 'Demonstração interativa com foco inicial, fechamento por Escape e retorno de foco ao acionador.';
        const footer = document.createElement('div');
        footer.className = 'dialog__footer';
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'button button--primary';
        btn.setAttribute('data-dialog-close', '');
        btn.textContent = 'Entendi';
        footer.appendChild(btn);
        body.appendChild(p);
        body.appendChild(footer);
      }
      openDialog(dlg, demoDialog);
    }
  }
});
