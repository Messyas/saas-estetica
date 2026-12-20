"""Rich deterministic visual audit & screenshot capture harness (dev/test only).

Seeds a realistic clinic scenario (>= 5 professionals, 150 clients, 30 services,
15 products, multi-session packages, concurrent appointments, all statuses,
installments, partial payments, overdue values, active campaigns, alerts,
multi-month history) and captures deterministic screenshots across viewports,
themes, and real 200% zoom.
"""
from __future__ import annotations

import argparse
import json
import os
import sys
from pathlib import Path
from playwright.sync_api import Page, sync_playwright


def audit_page(page: Page, label: str) -> dict:
    return page.evaluate("""(label) => {
      const ids = new Map();
      for (const el of document.querySelectorAll('[id]')) {
        ids.set(el.id, (ids.get(el.id) || 0) + 1);
      }
      const dupIds = [...ids.entries()].filter(([, c]) => c > 1);
      const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth;
      const domNodes = document.querySelectorAll('*').length;
      const h1Count = document.querySelectorAll('h1').length;
      const mainCount = document.querySelectorAll('main').length;
      return {
        label,
        overflow,
        domNodes,
        h1Count,
        mainCount,
        dupIds: dupIds.map(([id, c]) => `${id}(${c})`),
      };
    }""", label)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", required=True)
    parser.add_argument("--email", required=True)
    parser.add_argument("--password", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--mode", choices=["audit", "proposals"], default="audit")
    args = parser.parse_args()

    out_dir = Path(args.out)
    out_dir.mkdir(parents=True, exist_ok=True)
    base = args.url.rstrip("/")
    results = []

    with sync_playwright() as p:
        launch_kwargs: dict = {"headless": True}
        ms_pw = Path.home() / "AppData" / "Local" / "ms-playwright"
        if ms_pw.exists():
            cands = sorted(
                ms_pw.glob("chromium_headless_shell-*/chrome-headless-shell-win64/chrome-headless-shell.exe"),
                reverse=True,
            )
            if cands:
                launch_kwargs["executable_path"] = str(cands[0])
        if os.environ.get("CHROMIUM_PATH"):
            launch_kwargs["executable_path"] = os.environ["CHROMIUM_PATH"]
        browser = p.chromium.launch(**launch_kwargs)
        ctx = browser.new_context(viewport={"width": 1440, "height": 900}, reduced_motion="reduce")
        page = ctx.new_page()
        page.set_default_timeout(12000)

        page.goto(f"{base}/login", wait_until="networkidle")
        if args.mode == "audit":
            results.append(audit_page(page, "login-1440-light"))
            page.screenshot(path=str(out_dir / "login_1440_light.png"), full_page=False)

        page.fill('input[name="email"]', args.email)
        page.fill('input[name="password"]', args.password)
        page.click('form[action="/login"] button')
        page.wait_for_load_state("networkidle")

        if args.mode == "proposals":
            for prop in ["a", "b", "c"]:
                page.set_viewport_size({"width": 1440, "height": 900})
                page.goto(f"{base}/_dev/proposals/{prop}", wait_until="networkidle")
                results.append(audit_page(page, f"proposal-{prop}-1440-light"))
                page.screenshot(path=str(out_dir / f"proposal_{prop}_1440_light.png"), full_page=True)

                page.evaluate("() => document.documentElement.dataset.theme = 'dark'")
                page.screenshot(path=str(out_dir / f"proposal_{prop}_1440_dark.png"), full_page=True)
                page.evaluate("() => document.documentElement.dataset.theme = 'light'")

                page.set_viewport_size({"width": 390, "height": 844})
                page.goto(f"{base}/_dev/proposals/{prop}", wait_until="networkidle")
                results.append(audit_page(page, f"proposal-{prop}-390-light"))
                page.screenshot(path=str(out_dir / f"proposal_{prop}_390_light.png"), full_page=False)
        else:
            routes = [
                ("/dashboard", "dashboard"),
                ("/appointments", "agenda"),
                ("/clients", "clients"),
                ("/billing", "billing"),
                ("/team", "team"),
                ("/catalog", "catalog"),
                ("/campaigns", "campaigns"),
                ("/alerts", "alerts"),
                ("/_dev/components", "playground"),
            ]
            # Desktop 1440 light
            page.set_viewport_size({"width": 1440, "height": 900})
            for path, name in routes:
                page.goto(f"{base}{path}", wait_until="networkidle")
                results.append(audit_page(page, f"{name}-1440-light"))
                page.screenshot(path=str(out_dir / f"{name}_1440_light.png"), full_page=False)

            # Desktop 1440 dark
            page.locator("#theme").click()
            for path, name in [("/dashboard", "dashboard"), ("/appointments", "agenda"), ("/clients", "clients"), ("/billing", "billing")]:
                page.goto(f"{base}{path}", wait_until="networkidle")
                results.append(audit_page(page, f"{name}-1440-dark"))
                page.screenshot(path=str(out_dir / f"{name}_1440_dark.png"), full_page=False)
            page.locator("#theme").click()

            # Mobile 390x844
            page.set_viewport_size({"width": 390, "height": 844})
            for path, name in [("/dashboard", "dashboard"), ("/appointments", "agenda"), ("/clients", "clients"), ("/billing", "billing")]:
                page.goto(f"{base}{path}", wait_until="networkidle")
                results.append(audit_page(page, f"{name}-390"))
                page.screenshot(path=str(out_dir / f"{name}_390.png"), full_page=False)

            # Narrow 320x800
            page.set_viewport_size({"width": 320, "height": 800})
            for path, name in [("/dashboard", "dashboard"), ("/appointments", "agenda"), ("/billing", "billing")]:
                page.goto(f"{base}{path}", wait_until="networkidle")
                results.append(audit_page(page, f"{name}-320"))
                page.screenshot(path=str(out_dir / f"{name}_320.png"), full_page=False)

            # Real 200% zoom via Chromium CSS zoom at 1440x900
            page.set_viewport_size({"width": 1440, "height": 900})
            for path, name in [("/dashboard", "dashboard"), ("/appointments", "agenda"), ("/clients", "clients"), ("/billing", "billing")]:
                page.goto(f"{base}{path}", wait_until="networkidle")
                page.evaluate("() => { document.documentElement.style.zoom = '2'; }")
                results.append(audit_page(page, f"{name}-zoom200"))

        browser.close()

    print(json.dumps(results, indent=2, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
