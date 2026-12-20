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
| Fixed-day visual regression | VERIFIED in Chromium | [Reference images](screenshots/redesign/baseline/) and `TestDenseCalendar` |
| Drag-and-drop rescheduling | NOT_IMPLEMENTED | conventional reschedule form kept (spec: only after core agenda) |

## Browser evidence

Run against a disposable PostgreSQL database with TEST_DATABASE_URL set. Install Python Playwright and Chromium as described in the browser test. Install axe-core 4.14.1 separately in a temporary directory. Set AXE_CORE_PATH to its absolute axe.min.js path and E2E_SCREENSHOTS to an absolute output directory. Neither tool ships to clients.

```sh
RUN_BROWSER=1 go test -count=1 -v -timeout=4m ./internal/platform/web -run '^TestBrowserAcceptance$'
```

The [selected screenshots](screenshots/redesign/after/) come from the browser fixture with synthetic records. The booked day and ready dashboard follow actual form submissions and worker processing. The earlier invalid SQL seed is not used. These are examples, not deterministic baselines. The audit covers nine light pages, the dark dashboard, the ready dashboard and the booked agenda. Confirm the individual axe log entries before reporting a pass.

## Dense calendar regression

Use a disposable TEST_DATABASE_URL, Python 3 with Playwright and Pillow, and CHROMIUM_PATH pointing to Chromium. Run from the repository root with absolute paths. The Go runner starts a local server, creates a test clinic and removes its schema afterwards.

```sh
RUN_VISUAL=1 VISUAL_BASELINE="$PWD/docs/screenshots/redesign/baseline" \
  E2E_SCREENSHOTS="$(mktemp -d)" go test -count=1 -v ./internal/platform/web -run '^TestDenseCalendar$'
```

Five professionals have five visits each on June 16, 2032. The short consecutive visits are 15 minutes apart. Check all 25 rendered rectangles for intersections, then open the first short visit by keyboard and verify focus returns on Escape. Capture 320 and 390 px light views and both themes at 1440 px. Set AXE_CORE_PATH to include all four accessibility checks.

Reference environment used Linux, Chromium 143.0.7499.0, Playwright 1.62.0, Pillow 13.0.0, system fonts, pt-BR and America/Manaus. Font substitution or native date controls can change results. The test saves a diff and fails if more than 100 pixels have a grayscale RGB difference of at least 12. Without VISUAL_BASELINE it still runs geometry and keyboard checks. Inspect any failure before updating images. Never use the reference directory for output.

## Pending

- Manual screen reader, browser zoom and cross-browser checks. Automated checks do not certify WCAG conformance.
- Dashboard screenshots contain a live clock and stay outside the pixel comparison.
