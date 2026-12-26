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
          const sideWrap = document.createElement('div');
          sideWrap.className = 'care-pair';
          const srcs = [];
          for (const item of selected) {
            const copy = item.closest('figure').cloneNode(true);
            copy.querySelector('label').remove();
            const fullSrc = copy.querySelector('a').href;
            copy.querySelector('img').src = fullSrc;
            srcs.push(fullSrc);
            sideWrap.append(copy);
          }
          const sliderWrap = document.createElement('div');
          sliderWrap.hidden = true;
          const stage = document.createElement('div');
          stage.className = 'care-slider';
          stage.style.setProperty('--split', '50%');
          const imgBottom = document.createElement('img');
          imgBottom.src = srcs[1];
          imgBottom.alt = 'Imagem de comparação posterior';
          const imgTop = document.createElement('img');
          imgTop.src = srcs[0];
          imgTop.alt = 'Imagem de comparação anterior';
          imgTop.className = 'care-slider__top';
          stage.append(imgBottom, imgTop);
          const range = document.createElement('input');
          range.type = 'range';
          range.min = '0';
          range.max = '100';
          range.value = '50';
          range.className = 'care-slider__range';
          range.setAttribute('aria-label', 'Posição do divisor antes e depois');
          range.addEventListener('input', () => stage.style.setProperty('--split', range.value + '%'));
          sliderWrap.append(stage, range);

          const toggle = document.createElement('button');
          toggle.type = 'button';
          toggle.className = 'button button--sm button--quiet';
          toggle.textContent = 'Modo deslizante (antes/depois)';
          toggle.addEventListener('click', () => {
            const showSlider = sliderWrap.hidden;
            sliderWrap.hidden = !showSlider;
            sideWrap.hidden = showSlider;
            toggle.textContent = showSlider ? 'Modo lado a lado' : 'Modo deslizante (antes/depois)';
          });
          pair.append(toggle, sideWrap, sliderWrap);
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

const mapForm = document.querySelector('[data-bodymap]');
if (mapForm) {
  const kindSelect = mapForm.querySelector('[data-bodymap-kind]');
  const svgs = [...mapForm.querySelectorAll('[data-svg-template]')];
  const listEl = mapForm.querySelector('[data-bodymap-list]');
  const hiddenInput = mapForm.elements.markers_json;
  const saveBtn = mapForm.querySelector('[data-bodymap-save]');
  let markers = [];

  function activeSVG() {
    return svgs.find(s => s.dataset.svgTemplate === kindSelect.value) || svgs[0];
  }

  function sync() {
    for (const s of svgs) {
      const show = s.dataset.svgTemplate === kindSelect.value;
      s.hidden = !show;
      const g = s.querySelector('[data-bodymap-pins]');
      g.replaceChildren();
      if (show) {
        const vb = s.viewBox.baseVal;
        markers.forEach((m, i) => {
          const ns = 'http://www.w3.org/2000/svg';
          const pin = document.createElementNS(ns, 'g');
          pin.setAttribute('class', 'care-bodymap-pin');
          const cx = (m.x / 100) * vb.width;
          const cy = (m.y / 100) * vb.height;
          const circle = document.createElementNS(ns, 'circle');
          circle.setAttribute('cx', cx.toFixed(1));
          circle.setAttribute('cy', cy.toFixed(1));
          circle.setAttribute('r', '9');
          const text = document.createElementNS(ns, 'text');
          text.setAttribute('x', cx.toFixed(1));
          text.setAttribute('y', cy.toFixed(1));
          text.textContent = String(i + 1);
          pin.append(circle, text);
          g.append(pin);
        });
      }
    }
    listEl.replaceChildren();
    markers.forEach((m, i) => {
      const row = document.createElement('div');
      row.className = 'form-grid care-item';
      const labelField = document.createElement('label');
      labelField.className = 'field';
      labelField.textContent = 'Ponto #' + (i + 1) + ' — Rótulo';
      const labelIn = document.createElement('input');
      labelIn.required = true;
      labelIn.maxLength = 80;
      labelIn.value = m.label;
      labelIn.placeholder = 'Ex. Toxina 4U glabela';
      labelIn.addEventListener('input', () => { m.label = labelIn.value; serialize(); });
      labelField.append(labelIn);

      const noteField = document.createElement('label');
      noteField.className = 'field';
      noteField.textContent = 'Observação (opcional)';
      const noteIn = document.createElement('input');
      noteIn.maxLength = 200;
      noteIn.value = m.note || '';
      noteIn.addEventListener('input', () => { m.note = noteIn.value; serialize(); });
      noteField.append(noteIn);

      const remove = document.createElement('button');
      remove.type = 'button';
      remove.className = 'button button--sm button--quiet';
      remove.textContent = 'Remover ponto';
      remove.addEventListener('click', () => {
        markers.splice(i, 1);
        sync();
      });
      row.append(labelField, noteField, remove);
      listEl.append(row);
    });
    serialize();
  }

  function serialize() {
    hiddenInput.value = JSON.stringify(markers);
    saveBtn.disabled = markers.length === 0 || markers.some(m => !m.label.trim());
  }

  kindSelect.addEventListener('change', () => {
    markers = [];
    sync();
  });

  for (const s of svgs) {
    s.addEventListener('click', event => {
      if (markers.length >= 30) return;
      const rect = s.getBoundingClientRect();
      const x = Math.max(0, Math.min(100, ((event.clientX - rect.left) / rect.width) * 100));
      const y = Math.max(0, Math.min(100, ((event.clientY - rect.top) / rect.height) * 100));
      markers.push({ x: Number(x.toFixed(1)), y: Number(y.toFixed(1)), label: 'Ponto ' + (markers.length + 1), note: '' });
      sync();
      activeSVG();
    });
  }
  sync();
}
