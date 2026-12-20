// The boosted shell replaces only body content. Bind once from the shared entrypoint.
let activeGrid;
let clock;
let tick;

function refreshTimeline() {
  const grid = document.querySelector('.cal-grid');
  if (grid === activeGrid) return;
  clearInterval(tick);
  const oldGrid = activeGrid;
  activeGrid = grid;
  if (!grid) return;
  const previous = oldGrid?.dataset.date === grid.dataset.date &&
    oldGrid.dataset.filter === grid.dataset.filter ? oldGrid.closest('.cal-scroll') : null;
  const cols = parseInt(grid.dataset.calCols || '1', 10);
  const colHeight = parseInt(grid.dataset.calHeight || '1248', 10);
  grid.style.setProperty('--cal-cols', String(Math.max(1, cols)));
  grid.style.setProperty('--col-height', `${colHeight}px`);

  for (const hr of grid.querySelectorAll('.cal-hour[data-top-px]')) {
    hr.style.setProperty('--hour-top', `${hr.dataset.topPx}px`);
  }
  for (const slot of grid.querySelectorAll('.cal-slot[data-top-px]')) {
    slot.style.setProperty('--slot-top', `${slot.dataset.topPx}px`);
  }
  for (const ev of grid.querySelectorAll('.cal-event[data-top-px]')) {
    ev.style.setProperty('--ev-top', `${ev.dataset.topPx}px`);
    ev.style.setProperty('--ev-height', `${ev.dataset.heightPx}px`);
    ev.style.setProperty('--lane-idx', ev.dataset.lane || '0');
    ev.style.setProperty('--lane-cnt', ev.dataset.lanes || '1');
  }
  grid.classList.add('cal-grid--positioned');
  try {
    clock = new Intl.DateTimeFormat('en-CA', {
      timeZone: grid.dataset.zone, hourCycle: 'h23',
      year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit'
    });
  } catch (error) {
    if (!(error instanceof RangeError)) throw error;
    clock = null; // Unknown time zone: keep the marker hidden.
  }
  if (clock) tick = window.setInterval(() => updateNowLines(grid), 60000);

  updateNowLines(grid);

  const scroller = grid.closest('.cal-scroll');
  if (scroller && !scroller.dataset.scrolledOnce) {
    scroller.dataset.scrolledOnce = '1';
    if (previous) {
      scroller.scrollTop = Number(previous.dataset.scrollTop || 0);
      scroller.scrollLeft = Number(previous.dataset.scrollLeft || 0);
      return;
    }
    const firstEv = [...grid.querySelectorAll('.cal-event[data-top-px]')]
      .sort((a,b) => Number(a.dataset.topPx) - Number(b.dataset.topPx))[0];
    const targetTop = firstEv ? Math.max(0, parseInt(firstEv.dataset.topPx || '0', 10) - 48) : 96;
    scroller.scrollTop = targetTop;
  }
}

function updateNowLines(grid) {
  const startMin = parseInt(grid.dataset.startMin || '420', 10);
  const pxPerMin = parseFloat(grid.dataset.pxPerMin || '1.6');
  const totalHeight = parseInt(grid.dataset.calHeight || '1248', 10);
  if (!clock || document.hidden) return;
  const parts = Object.fromEntries(clock.formatToParts(new Date()).map(p => [p.type, p.value]));
  const today = [parts.year, parts.month, parts.day].join('-');
  const curMin = Number(parts.hour) * 60 + Number(parts.minute);
  const topPx = Math.round((curMin - startMin) * pxPerMin);
  const visible = today === grid.dataset.date && topPx >= 0 && topPx <= totalHeight;

  for (const line of grid.querySelectorAll('[data-cal-now]')) {
    line.hidden = !visible;
    if (visible) line.style.setProperty('--now-top', `${topPx}px`);
  }
}

document.addEventListener('htmx:beforeSwap', () => {
  const scroller = activeGrid?.closest('.cal-scroll');
  if (scroller) {
    scroller.dataset.scrollTop = scroller.scrollTop;
    scroller.dataset.scrollLeft = scroller.scrollLeft;
  }
});
document.addEventListener('htmx:afterSwap', refreshTimeline);
document.addEventListener('htmx:historyRestore', refreshTimeline);
document.addEventListener('visibilitychange', () => {
  if (activeGrid) updateNowLines(activeGrid);
});
refreshTimeline();
