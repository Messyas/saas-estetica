# UI Acceptance — Redesign round 3

Base commit: `dd84a63`. See also [VISUAL_AUDIT.md](VISUAL_AUDIT.md), [UI_REFERENCE_MAP.md](UI_REFERENCE_MAP.md), [CORRECOES_CRITICAS.md](CORRECOES_CRITICAS.md).

## Status matrix

| Requirement | Status | Evidence |
| --- | --- | --- |
| Reference study (UI_REFERENCE_MAP) | IMPLEMENTED | `docs/UI_REFERENCE_MAP.md` |
| Before audit + screenshots | VERIFIED | `docs/screenshots/redesign/before/`, `tests/browser/visual_audit.py` |
| Three proposals + decision | VERIFIED | `/_dev/proposals/{a,b,c}`, `docs/screenshots/redesign/proposals/`, test `TestDevComponentsRouteGuardedByLocalEnv` |
| Tokens (light/dark, motion, spacing) | IMPLEMENTED | `scss/base/_tokens.scss`, `_reset.scss` |
| Components (kpi-strip, segmented, avatar, tabs, command, progress) | IMPLEMENTED | `scss/components/*`, playground `/_dev/components` |
| App shell + Ctrl+K palette | VERIFIED | `e2e.py` Journey 0 |
| Visual agenda (day timegrid, week, list, mobile cards) | VERIFIED (Go layout tests, HTMX slot geometry, booking and no-JS cards in Chromium) | `agenda_timeline_test.go`, `e2e.py` Journey 0b |
| Dashboards (clinic/admin) | VERIFIED | `dashboards_test.go` (<=5 SELECTs, finance gating) |
| Clients / Billing / other modules | IMPLEMENTED | templates; contracts of CORRECOES_CRITICAS preserved by `TestBrowserAcceptance` |
| 9 viewports overflow/DOM checks | VERIFIED | `e2e.py` viewport sweep |
| Real axe-core audit | OPTIONAL | Set AXE_CORE_PATH to the local axe.min.js file. The default run retains DOM checks only. |
| Deterministic visual regression (`after` set) | NOT_IMPLEMENTED | see Pending |
| Drag-and-drop rescheduling | NOT_IMPLEMENTED | conventional reschedule form kept (spec: only after core agenda) |

## Browser evidence

Run against a disposable PostgreSQL database with TEST_DATABASE_URL set. Install Python Playwright and Chromium as described in the browser test. Install axe-core 4.14.1 separately in a temporary directory. Set AXE_CORE_PATH to its absolute axe.min.js path and E2E_SCREENSHOTS to an absolute output directory. Neither tool ships to clients.

```sh
RUN_BROWSER=1 go test -count=1 -v -timeout=4m ./internal/platform/web -run '^TestBrowserAcceptance$'
```

The [selected screenshots](screenshots/redesign/after/) come from the browser fixture with synthetic records. The booked day and ready dashboard follow actual form submissions and worker processing. The earlier invalid SQL seed is not used. These are examples, not deterministic baselines. The audit covers nine light pages, the dark dashboard and the booked agenda. Confirm the individual axe log entries before reporting a pass.

## Pending

- Pixel comparisons with fixed dates and a dense multi-professional fixture.
- Manual screen reader, zoom and cross-browser checks. Automated checks do not certify WCAG conformance.
