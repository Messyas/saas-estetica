// Route-scoped agenda visual timeline controller (loaded on agenda routes only).
// Positions blocks using CSSOM custom properties to stay 100% compliant with strict CSP.

function positionTimeline(root = document) {
  const grid = root.querySelector?.('.cal-grid') || document.querySelector('.cal-grid');
  if (!grid) return;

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

  updateNowLines(grid);

  const scroller = grid.closest('.cal-scroll');
  if (scroller && !scroller.dataset.scrolledOnce) {
    scroller.dataset.scrolledOnce = '1';
    const firstEv = grid.querySelector('.cal-event[data-top-px]');
    const targetTop = firstEv ? Math.max(0, parseInt(firstEv.dataset.topPx || '0', 10) - 48) : 96;
    scroller.scrollTop = targetTop;
  }
}

function updateNowLines(grid) {
  const startMin = parseInt(grid.dataset.startMin || '420', 10);
  const pxPerMin = parseFloat(grid.dataset.pxPerMin || '1.6');
  const totalHeight = parseInt(grid.dataset.calHeight || '1248', 10);
  const now = new Date();
  const curMin = now.getHours() * 60 + now.getMinutes();
  const topPx = Math.round((curMin - startMin) * pxPerMin);
  const visible = topPx >= 0 && topPx <= totalHeight;

  for (const line of grid.querySelectorAll('[data-cal-now]')) {
    line.hidden = !visible;
    if (visible) line.style.setProperty('--now-top', `${topPx}px`);
  }
}

document.addEventListener('DOMContentLoaded', () => positionTimeline(document));
document.addEventListener('htmx:afterSwap', event => {
  positionTimeline(event.detail?.target || document);
});

window.setInterval(() => {
  const grid = document.querySelector('.cal-grid');
  if (grid) updateNowLines(grid);
}, 60000);
