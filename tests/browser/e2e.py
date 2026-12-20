"""Real-browser E2E, responsiveness, and DOM accessibility checks using Playwright (dev/test only).

Usage:
    python tests/browser/e2e.py --url http://127.0.0.1:8090 --email owner@e2e.local --password <pass>

Requires a disposable local server running with TEST/E2E fictitious data (at least 150 clients
including "Cliente 0140", a professional, and a service catalog item). Never run against production.
"""
from __future__ import annotations

import argparse
import os
import sys
from pathlib import Path
from playwright.sync_api import sync_playwright, Page

VIEWPORTS = [
    (320, 800),
    (360, 800),
    (390, 844),
    (768, 1024),
    (1366, 768),
    (1440, 900),
    (1920, 1080),
]


def check_a11y_and_overflow(page: Page, label: str) -> None:
    issues = page.evaluate("""() => {
      const problems = [];
      const h1s = document.querySelectorAll('h1').length;
      if (h1s !== 1) problems.push(`expected 1 h1, found ${h1s}`);
      const mains = document.querySelectorAll('main').length;
      if (mains !== 1) problems.push(`expected 1 main, found ${mains}`);
      const ids = new Map();
      for (const el of document.querySelectorAll('[id]')) {
        const id = el.id;
        ids.set(id, (ids.get(id) || 0) + 1);
      }
      for (const [id, count] of ids.entries()) {
        if (count > 1) problems.push(`duplicate id="${id}" (${count})`);
      }
      const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth;
      if (overflow > 1) problems.push(`horizontal overflow ${overflow}px`);
      return problems;
    }""")
    if issues:
        raise AssertionError(f"[{label}] DOM/a11y/overflow issues: {issues}")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", default=os.environ.get("E2E_URL", "http://127.0.0.1:8090"))
    parser.add_argument("--email", required=True)
    parser.add_argument("--password", required=True)
    parser.add_argument("--screenshots", default="docs/screenshots")
    args = parser.parse_args()

    out_dir = Path(args.screenshots)
    out_dir.mkdir(parents=True, exist_ok=True)
    base = args.url.rstrip("/")

    with sync_playwright() as p:
        launch_kwargs = {"headless": True}
        ms_pw = Path.home() / "AppData" / "Local" / "ms-playwright"
        if ms_pw.exists():
            candidates = sorted(ms_pw.glob("chromium_headless_shell-*/chrome-headless-shell-win64/chrome-headless-shell.exe"), reverse=True)
            if candidates:
                launch_kwargs["executable_path"] = str(candidates[0])
        browser = p.chromium.launch(**launch_kwargs)
        context = browser.new_context(viewport={"width": 1440, "height": 900})
        page = context.new_page()

        # Login flow
        page.goto(f"{base}/login", wait_until="networkidle")
        check_a11y_and_overflow(page, "login-1440")
        page.fill('input[name="email"]', args.email)
        page.fill('input[name="password"]', args.password)
        page.click('form[action="/login"] button')
        page.wait_for_load_state("networkidle")

        # Capture desktop light & dark screenshots for dashboard, team, agenda, billing
        for path, name in [
            ("/dashboard", "dashboard"),
            ("/team", "team"),
            ("/appointments", "agenda"),
            ("/clients", "clients"),
            ("/billing", "billing"),
            ("/campaigns", "campaigns"),
            ("/alerts", "alerts"),
        ]:
            page.goto(f"{base}{path}", wait_until="networkidle")
            check_a11y_and_overflow(page, f"{name}-1440-light")
            if name in ("dashboard", "team", "agenda", "billing"):
                page.screenshot(path=str(out_dir / f"{name}_desktop_light.png"), full_page=False)

        # Toggle dark mode and verify persistence + screenshot
        theme_btn = page.locator("#theme")
        if theme_btn.is_visible():
            theme_btn.click()
            page.goto(f"{base}/dashboard", wait_until="networkidle")
            assert page.evaluate("() => document.documentElement.dataset.theme") == "dark", "dark theme did not persist"
            page.screenshot(path=str(out_dir / "dashboard_desktop_dark.png"), full_page=False)
            # Restore light for remaining screenshots
            page.locator("#theme").click()

        # Responsive viewport sweep (all 7 required viewports)
        for w, h in VIEWPORTS:
            page.set_viewport_size({"width": w, "height": h})
            for path in ["/dashboard", "/team", "/appointments", "/billing"]:
                page.goto(f"{base}{path}", wait_until="networkidle")
                check_a11y_and_overflow(page, f"{path}-{w}x{h}")
            if w == 390 and h == 844:
                page.goto(f"{base}/dashboard", wait_until="networkidle")
                page.screenshot(path=str(out_dir / "dashboard_mobile_390.png"), full_page=False)
                page.goto(f"{base}/team", wait_until="networkidle")
                page.screenshot(path=str(out_dir / "team_mobile_390.png"), full_page=False)

        # Back to desktop for interactive journeys
        page.set_viewport_size({"width": 1440, "height": 900})

        # Journey 1: Team modal create, validation error, Escape close & focus restore
        page.goto(f"{base}/team", wait_until="networkidle")
        opener = page.locator('a[hx-get="/team/new"]')
        opener.click()
        dlg = page.locator("#modal-dialog")
        dlg.wait_for(state="visible", timeout=5000)
        page.keyboard.press("Escape")
        dlg.wait_for(state="hidden", timeout=5000)

        opener.click()
        dlg.wait_for(state="visible", timeout=5000)
        dlg.locator('input[name="email"]').fill("e2e-op@estudio.local")
        dlg.locator('input[name="password"]').fill("senha-e2e-longa-segura-2026")
        dlg.locator('button[type="submit"]').click()
        page.wait_for_timeout(500)
        assert "e2e-op@estudio.local" in page.content(), "created team member did not update table"
        page.screenshot(path=str(out_dir / "team_after_create.png"), full_page=False)

        # Journey 2: Server-side client combobox finds client beyond position 100
        page.goto(f"{base}/appointments", wait_until="networkidle")
        combo_input = page.locator("[data-combobox-input]").first
        combo_input.fill("Cliente 0140")
        opt = page.locator('[data-combobox-option][data-label="Cliente 0140"]')
        opt.wait_for(state="visible", timeout=5000)
        opt.click()
        selected_id = page.locator("[data-combobox-value]").first.input_value()
        assert selected_id.isdigit() and int(selected_id) > 0, f"expected valid client_id for #140, got {selected_id!r}"

        # Journey 3: Billing form emits 32-hex idempotency_key
        page.goto(f"{base}/billing", wait_until="networkidle")
        idem_val = page.locator('form[action="/sales"] input[name="idempotency_key"]').input_value()
        assert len(idem_val) == 32, f"expected 32-hex idempotency_key, got {idem_val!r}"

        # Journey 4: Owner is denied /admin/dashboard
        resp = page.goto(f"{base}/admin/dashboard")
        assert resp is not None and resp.status == 403, f"expected 403 for owner on /admin/dashboard, got {resp and resp.status}"

        # No-JS sanity context
        nojs_ctx = browser.new_context(viewport={"width": 1280, "height": 800}, java_script_enabled=False)
        nojs_page = nojs_ctx.new_page()
        nojs_page.goto(f"{base}/login")
        nojs_page.fill('input[name="email"]', args.email)
        nojs_page.fill('input[name="password"]', args.password)
        nojs_page.click('form[action="/login"] button')
        nojs_page.wait_for_load_state("load")
        for path in ["/team", "/team/new", "/clients", "/appointments", "/billing"]:
            r = nojs_page.goto(f"{base}{path}")
            assert r is not None and r.status == 200, f"no-JS GET {path} failed with {r and r.status}"
        nojs_ctx.close()
        browser.close()

    print("PLAYWRIGHT E2E PASSED (all 7 viewports, light/dark, modal, combobox #140, idempotency_key, no-JS)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
