// Local module. No persistent storage of form values or signatures.
const add = document.querySelector('[data-add-concern]');
function bindPrior(block) {
  const status = block.querySelector('[name=prior_status]');
  const list = block.querySelector('[data-prior-list]');
  const button = block.querySelector('[data-add-prior]');
  function refresh() {
    list.hidden = status.value !== 'yes';
    button.hidden = list.hidden;
    for (const input of list.querySelectorAll('input')) input.disabled = list.hidden;
  }
  refresh();
  button.disabled = list.childElementCount >= 12;
  status.addEventListener('change', refresh);
  button.addEventListener('click', () => {
    const row = list.querySelector('[data-prior-row]').cloneNode(true);
    for (const input of row.querySelectorAll('input')) input.value = '';
    list.append(row);
    row.querySelector('input').focus();
    button.disabled = list.querySelectorAll('[data-prior-row]').length >= 12;
  });
}

if (add) {
  const list = document.querySelector('[data-concerns]');
  const template = document.querySelector('[data-concern]');
  function update() {
    [...list.children].forEach((block, i) => {
      block.querySelector('legend').textContent = 'Queixa ' + (i + 1);
      for (const input of block.querySelectorAll('[data-prior-row] input')) {
        input.name = input.name.replace(/_\d+$/, '_' + (i + 1));
      }
    });
    add.disabled = list.childElementCount >= 12;
  }
  function prepare(block) {
    bindPrior(block);
    if (block === list.firstElementChild) return;
    block.querySelector('[name=title]').required = true;
    block.querySelector('[name=category]').required = true;
    const remove = document.createElement('button');
    remove.type = 'button';
    remove.className = 'button button--quiet';
    remove.textContent = 'Remover queixa';
    remove.addEventListener('click', () => {
      if (!window.confirm('Remover a queixa deste formulário? Salve para confirmar a alteração.')) return;
      block.remove();
      update();
      add.focus();
    });
    block.append(remove);
  }
  for (const block of list.children) prepare(block);
  update();
  add.hidden = false;
  add.addEventListener('click', () => {
    const block = template.content.firstElementChild.cloneNode(true);
    list.append(block);
    prepare(block);
    update();
    block.querySelector('[name=title]').focus();
  });
}

function bindGallery() {
  const pair = document.querySelector('.care-pair');
  if (pair) {
    const choices = [...document.querySelectorAll('[data-compare]')];
    for (const label of choices) {
      label.hidden = false;
      label.addEventListener('change', () => {
        const selected = choices.filter(item => item.querySelector('input').checked);
        for (const item of choices) {
          item.querySelector('input').disabled = selected.length >= 2 && !selected.includes(item);
        }
        pair.replaceChildren();
        if (selected.length === 2) {
          for (const item of selected) {
            const copy = item.closest('figure').cloneNode(true);
            copy.querySelector('label').remove();
            copy.querySelector('img').src = copy.querySelector('a').href;
            pair.append(copy);
          }
          pair.scrollIntoView({block: 'nearest'});
        }
      });
    }
  }
}

async function pollGallery() {
  const gallery = document.querySelector('[data-gallery]');
  const link = gallery?.querySelector('[data-refresh]');
  if (!link || !location.search.includes('gallery=1')) return;
  if (document.hidden || !gallery.closest('details')?.open ||
      gallery.querySelector('input:checked, :focus')) {
    setTimeout(pollGallery, 2500);
    return;
  }
  try {
    const response = await fetch(link.href, {
      headers: {'X-Care-Gallery': '1'}, cache: 'no-store', redirect: 'error'
    });
    if (!response.ok) throw new Error('gallery_refresh_denied');
    const doc = new DOMParser().parseFromString(await response.text(), 'text/html');
    const next = doc.querySelector('[data-gallery]');
    if (!next) throw new Error('gallery_response_invalid');
    if (!gallery.querySelector('input:checked, :focus') &&
        next.dataset.pending !== gallery.dataset.pending) {
      gallery.replaceWith(next);
      bindGallery();
    }
    setTimeout(pollGallery, 2500);
  } catch {
    link.textContent = 'Atualização interrompida. Recarregar galeria';
  }
}
bindGallery();
setTimeout(pollGallery, 1200);

const form = document.querySelector('[data-signing]');
if (form) {
  const canvas = form.querySelector('canvas');
  const ctx = canvas.getContext('2d');
  const clear = form.querySelector('[data-clear]');
  const accept = form.querySelector('[value=accepted]');
  let pointer;
  function reset() {
    pointer = undefined;
    accept.disabled = true;
    form.elements.ink.value = '';
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
  }
  function point(event) {
    const rect = canvas.getBoundingClientRect();
    return [(event.clientX - rect.left) * canvas.width / rect.width,
            (event.clientY - rect.top) * canvas.height / rect.height];
  }
  reset();
  clear.hidden = false;
  clear.addEventListener('click', reset);
  ctx.lineWidth = 3;
  ctx.lineCap = 'round';
  canvas.addEventListener('pointerdown', event => {
    if (!event.isPrimary) return;
    pointer = event.pointerId;
    canvas.setPointerCapture(pointer);
    ctx.beginPath();
    ctx.moveTo(...point(event));
  });
  canvas.addEventListener('pointermove', event => {
    if (event.pointerId !== pointer) return;
    ctx.lineTo(...point(event));
    ctx.stroke();
    accept.disabled = false;
  });
  canvas.addEventListener('lostpointercapture', () => { pointer = undefined; });
  form.addEventListener('submit', event => {
    if (event.submitter?.value === 'accepted') form.elements.ink.value = canvas.toDataURL('image/png');
  });
  if (location.pathname === '/signing') setTimeout(() => location.replace('/signing'), 600000);
}

window.addEventListener('pagehide', () => {
  document.body.replaceChildren();
});
window.addEventListener('pageshow', event => {
  if (event.persisted) location.reload();
});

const completion = document.querySelector('[data-completion]');
if (completion) {
  const form = completion.closest('form');
  const progress = completion.querySelector('progress');
  const status = completion.querySelector('[role=status]');
  const questions = [...form.querySelectorAll('[data-question]')].map(block => {
    const choice = block.querySelector('select');
    const details = block.querySelector('[data-detail]');
    const field = details.querySelector('textarea');
    return () => {
      const active = choice.value === block.dataset.question;
      details.hidden = !active;
      field.disabled = !active;
      field.required = active;
      field.setCustomValidity(active && !field.value.trim() ? 'Informe os detalhes.' : '');
      return choice.value && (!active || field.value.trim());
    };
  });
  function refreshCompletion() {
    const count = questions.filter(check => check()).length;
    if (progress.value === count && status.textContent) return;
    progress.value = count;
    status.textContent = count + ' de ' + questions.length + ' respostas completas';
  }
  form.addEventListener('input', refreshCompletion);
  form.addEventListener('change', refreshCompletion);
  refreshCompletion();
  completion.hidden = false;
}
