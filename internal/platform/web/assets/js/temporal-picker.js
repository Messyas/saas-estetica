const locale = 'pt-BR';
const monthLong = new Intl.DateTimeFormat(locale, { month: 'long', year: 'numeric' });
const monthShort = new Intl.DateTimeFormat(locale, { month: 'short' });
const dayLong = new Intl.DateTimeFormat(locale, { dateStyle: 'full' });
const pad = n => String(n).padStart(2, '0');
const dateValue = d => `${String(d.getFullYear()).padStart(4, '0')}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

function node(tag, className, text) {
  const el = document.createElement(tag);
  if (className) el.className = className;
  if (text) el.textContent = text;
  return el;
}

function button(text, action, variant = 'quiet') {
  const el = node('button', `button button--sm button--${variant}`, text);
  el.type = 'button';
  el.addEventListener('click', action);
  return el;
}

function temporalAllowed(field, value) {
  if (!value) return !field.required;
  return (!field.min || value >= field.min) && (!field.max || value <= field.max);
}

function timePicker(field, content, footer, commit) {
  const [hour = '09', minute = '00'] = field.value ? field.value.split(':') : [];
  const controls = node('div', 'temporal-picker__time');
  function selectPart(name, size, value) {
    const label = node('label', 'field', name);
    const select = node('select');
    select.setAttribute('aria-label', name);
    for (let n = 0; n < size; n++) {
      const option = node('option', '', pad(n));
      option.value = pad(n);
      select.append(option);
    }
    select.value = value;
    label.append(select);
    controls.append(label);
    return select;
  }
  const hours = selectPart('Hora', 24, hour);
  const minutes = selectPart('Minuto', 60, minute);
  content.append(controls);
  const value = () => `${hours.value}:${minutes.value}`;
  const apply = button('Aplicar horário', () => commit(value()), 'primary');
  const sync = () => { apply.disabled = !temporalAllowed(field, value()); };
  controls.addEventListener('change', sync);
  sync();
  footer.append(apply);
  return hours;
}

function calendarPicker(field, content, footer, commit) {
  const monthOnly = field.getAttribute('type') === 'month';
  const today = new Date();
  const cap = date => dateValue(date).slice(0, monthOnly ? 7 : 10);
  const stored = new Date(field.value + (monthOnly ? '-01' : '') + 'T12:00:00');
  const selected = Number.isNaN(stored.getTime()) ? today : stored;
  let current = new Date(selected);
  current.setDate(1);
  current.setHours(12, 0, 0, 0);
  const header = node('div', 'temporal-picker__header');
  const title = node('strong');
  title.setAttribute('aria-live', 'polite');
  const shift = offset => {
    const next = new Date(current);
    if (monthOnly) next.setFullYear(next.getFullYear() + offset);
    else next.setMonth(next.getMonth() + offset);
    if (next.getFullYear() < 1 || next.getFullYear() > 9999) return;
    current = next;
    render();
  };
  const previous = button('‹', () => shift(-1));
  const next = button('›', () => shift(1));
  previous.setAttribute('aria-label', monthOnly ? 'Ano anterior' : 'Mês anterior');
  next.setAttribute('aria-label', monthOnly ? 'Próximo ano' : 'Próximo mês');
  header.append(previous, title, next);
  const grid = node('div', monthOnly ? 'temporal-picker__months' : 'temporal-picker__days');
  content.append(header, grid);

  function render(focusValue) {
    title.textContent = monthOnly ? String(current.getFullYear()) : monthLong.format(current);
    grid.replaceChildren();
    if (!monthOnly) {
      for (const day of ['Seg', 'Ter', 'Qua', 'Qui', 'Sex', 'Sáb', 'Dom']) {
        const weekday = node('span', 'temporal-picker__weekday', day);
        weekday.setAttribute('aria-hidden', 'true');
        grid.append(weekday);
      }
      for (let n = 0; n < (current.getDay() + 6) % 7; n++) grid.append(node('span'));
    }
    const end = new Date(current);
    end.setMonth(current.getMonth() + 1, 0);
    const length = monthOnly ? 12 : end.getDate();
    for (let n = 0; n < length; n++) {
      const date = new Date(current);
      if (monthOnly) date.setMonth(n);
      else date.setDate(n + 1);
      const value = cap(date);
      const choice = button(monthOnly ? monthShort.format(date).replace('.', '') : String(n + 1), () => commit(value));
      choice.dataset.value = value;
      choice.disabled = !temporalAllowed(field, value);
      choice.tabIndex = -1;
      choice.setAttribute('aria-label', monthOnly ? monthLong.format(date) : dayLong.format(date));
      choice.setAttribute('aria-pressed', String(value === field.value));
      if (value === cap(today)) choice.setAttribute('aria-current', 'date');
      grid.append(choice);
    }
    const focus = (focusValue && grid.querySelector(`[data-value="${focusValue}"]:enabled`)) ||
      grid.querySelector('[aria-pressed=true]:enabled, [aria-current=date]:enabled') ||
      grid.querySelector('button:enabled');
    if (focus) focus.tabIndex = 0;
    if (focusValue) (focus || previous).focus();
    return focus || previous;
  }

  grid.addEventListener('keydown', event => {
    const value = event.target.dataset.value;
    const stride = monthOnly ? 3 : 7;
    const offset = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -stride, ArrowDown: stride }[event.key];
    if (!value || !offset) return;
    event.preventDefault();
    const date = new Date(value + (monthOnly ? '-01' : '') + 'T12:00:00');
    if (monthOnly) date.setMonth(date.getMonth() + offset);
    else date.setDate(date.getDate() + offset);
    if (date.getFullYear() < 1 || date.getFullYear() > 9999 || !temporalAllowed(field, cap(date))) return;
    const focusValue = cap(date);
    date.setDate(1);
    current = date;
    render(focusValue);
  });

  const now = button(monthOnly ? 'Mês atual' : 'Hoje', () => commit(cap(today)));
  now.disabled = !temporalAllowed(field, cap(today));
  footer.append(now);
  return render();
}

export function openTemporalPicker(field, trigger) {
  if (document.querySelector('.temporal-picker[open]')) return;
  const dialog = node('dialog', 'dialog temporal-picker');
  const type = trigger.dataset.picker;
  const title = node('h2', '', { date: 'Escolher data', month: 'Escolher mês', time: 'Escolher horário' }[type]);
  title.id = 'temporal-picker-title';
  dialog.setAttribute('aria-labelledby', title.id);
  const header = node('div', 'dialog__header');
  header.append(title, button('Fechar', () => dialog.close()));
  const content = node('div', 'dialog__body');
  const footer = node('div', 'dialog__footer');

  function commit(value) {
    if (!temporalAllowed(field, value) || (value === '' && field.required)) return;
    dialog.close();
    if (field.value === value) return;
    field.value = value;
    field.dispatchEvent(new Event('input', { bubbles: true }));
    field.dispatchEvent(new Event('change', { bubbles: true }));
  }

  if (!field.required) footer.append(button('Limpar', () => commit('')));
  const initial = type === 'time' ? timePicker(field, content, footer, commit) : calendarPicker(field, content, footer, commit);
  content.append(footer);
  dialog.append(header, content);
  dialog.addEventListener('close', () => {
    dialog.remove();
    if (trigger.isConnected) trigger.focus({ preventScroll: true });
  }, { once: true });
  document.body.append(dialog);
  dialog.showModal();
  initial.focus({ preventScroll: true });
}
