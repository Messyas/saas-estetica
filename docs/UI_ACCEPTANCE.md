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
| Visual agenda (day timegrid, week, list, mobile cards) | VERIFIED (server layout via unit tests; slot click in browser) | `agenda_timeline_test.go`, `e2e.py` Journey 0b |
| Dashboards (clinic/admin) | VERIFIED | `dashboards_test.go` (<=5 SELECTs, finance gating) |
| Clients / Billing / other modules | IMPLEMENTED | templates; contracts of CORRECOES_CRITICAS preserved by `TestBrowserAcceptance` |
| 9 viewports overflow/DOM checks | VERIFIED | `e2e.py` viewport sweep |
| Real axe-core audit | NOT_IMPLEMENTED | only custom DOM checks (h1/main/duplicate ids/overflow) |
| Deterministic visual regression (`after` set) | NOT_IMPLEMENTED | see Pending |
| Drag-and-drop rescheduling | NOT_IMPLEMENTED | conventional reschedule form kept (spec: only after core agenda) |

## Pending (real)
- The `docs/screenshots/redesign/after/` capture attempt ran against an unseeded database (seed SQL failed: wrong CLI subcommand names and column names `payments.received_at`, `alerts.occurrence_key`). Those images were discarded as invalid; re-capture with a fixed seed.
- Agenda timeline blocks are positioned by `assets/js/agenda.js` (CSP-safe custom properties); without JS the blocks fall back to a stacked list per column.
- Axe-core and pixel-diff regression are not wired in.
- Impeccable detector leftovers are advisory (`dialog` inset, shadow/hairline, grid-line gradient in the agenda hour lines, which is a real measurement surface).
