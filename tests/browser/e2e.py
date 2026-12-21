"""Real-browser E2E acceptance suite, visual matrix, and DOM/a11y checks (Playwright, dev/test only).

Usage:
    uv run --with "playwright==1.58.0" python tests/browser/e2e.py \
        --url http://127.0.0.1:8090 --email owner@e2e.local --password <pass> \
        --screenshots docs/screenshots/after

For isolated data and the worker assertion, run TestBrowserAcceptance from Go.
"""
from __future__ import annotations

import argparse
import os
import sys
from datetime import date, timedelta
from pathlib import Path

from playwright.sync_api import Page, Route, expect, sync_playwright

VIEWPORTS = [
    (320, 800),
    (360, 800),
    (390, 844),
    (430, 932),
    (768, 1024),
    (1024, 768),
    (1280, 720),
    (1440, 900),
    (1920, 1080),
]


def check_a11y_and_overflow(page: Page, label: str, allow_no_h1: bool = False) -> None:
    issues = page.evaluate("""(allowNoH1) => {
      const problems = [];
      const h1s = document.querySelectorAll('h1').length;
      if (!allowNoH1 && h1s !== 1) problems.push(`expected 1 h1, found ${h1s}`);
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
    }""", allow_no_h1)
    if issues:
        raise AssertionError(f"[{label}] DOM/a11y/overflow issues: {issues}")


def check_axe(page: Page, label: str) -> None:
    # Use only a locally installed test dependency. Keep it out of production assets.
    source = os.getenv("AXE_CORE_PATH")
    if not source:
        return
    if not page.evaluate("typeof window.axe === 'object'"):
        page.evaluate(Path(source).read_text(encoding="utf-8") + ";void 0")
    violations = page.evaluate("""async () => {
        const report = await axe.run({
            runOnly: { type: 'tag', values: [
                'wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'
            ] }
        });
        return report.violations.map(v => [v.id, v.nodes.length, v.nodes[0].target,
                                           v.nodes[0].failureSummary]);
    }""")
    assert not violations, f"{label}: {violations}"
    print(f"axe passed: {label}", flush=True)


def check_workspace_shell(page: Page, base: str) -> None:
    canvas = page.get_by_role("region", name="Conteúdo da página")
    topbar = page.locator(".topbar")
    body = canvas.locator(".workspace__body")
    page.set_viewport_size({"width": 2560, "height": 900})
    page.goto(f"{base}/team")
    assert abs(body.bounding_box()["width"] - canvas.evaluate("el => el.clientWidth")) <= 1, "workspace content should fill the canvas"
    for width, padding in [(360, "16px"), (768, "24px"), (1440, "24px")]:
        page.set_viewport_size({"width": width, "height": 640})
        page.goto(f"{base}/clients")
        expect(body).to_have_css("padding-inline-start", padding)
        top = topbar.bounding_box()["y"]
        canvas.focus()
        page.keyboard.press("End")
        page.wait_for_function(
            "() => document.querySelector('.workspace__canvas').scrollTop > 0"
        )
        assert page.evaluate("window.scrollY") == 0, f"document scrolled at {width}px"
        assert topbar.bounding_box()["y"] == top
        if width <= 768:
            panel = canvas.bounding_box()
            nav = page.locator(".mobile-nav").bounding_box()
            assert panel["y"] + panel["height"] <= nav["y"] + 1

    agenda = page.locator('#side a[href="/"]')
    icon = agenda.locator("svg [pathLength]").first
    agenda.hover()
    expect(icon).to_have_css("animation-name", "sidebar-icon-draw")
    page.mouse.move(400, 5)
    page.keyboard.press("Tab")
    agenda.focus()
    expect(icon).to_have_css("animation-name", "sidebar-icon-draw")
    page.emulate_media(reduced_motion="reduce")
    expect(icon).to_have_css("animation-name", "none")
    page.emulate_media(reduced_motion="no-preference")

    page.locator("#toggle").click()
    expect(page.get_by_role("navigation", name="Principal").get_by_role("link", name="Agenda")).to_be_visible()
    page.evaluate("""() => {
        window.sidebarWidths = [];
        document.body.addEventListener('htmx:beforeProcessNode', event => {
            if (event.detail.elt.id === 'shell') {
                window.sidebarWidths.push(getComputedStyle(event.detail.elt).gridTemplateColumns);
            }
        });
    }""")
    page.evaluate("window.shellNavigationProbe = true")
    agenda.click()
    expect(page.locator("h1")).to_be_focused()
    widths = page.evaluate("window.sidebarWidths")
    assert widths and all(float(width.split()[0].replace("px", "")) < 90 for width in widths), widths
    assert page.evaluate("window.shellNavigationProbe === true")
    assert canvas.evaluate("el => el.scrollTop") == 0
    page.go_back()
    expect(page.locator('.sidebar a[href="/clients"]')).to_have_attribute("aria-current", "page")
    expect(page.locator("#toggle")).to_have_attribute("aria-expanded", "false")
    expect(page.locator("#theme")).to_be_visible()
    page.reload()
    expect(page.locator("#toggle")).to_have_attribute("aria-expanded", "false")
    page.locator("#toggle").click()

    page.set_viewport_size({"width": 360, "height": 640})
    mobile = page.get_by_role("navigation", name="Navegação rápida")
    page.evaluate("window.shellNavigationProbe = true")
    mobile.get_by_role("link", name="Agenda").click()
    expect(mobile.get_by_role("link", name="Agenda")).to_have_attribute("aria-current", "page")
    assert page.evaluate("window.shellNavigationProbe === true")

    page.set_viewport_size({"width": 1440, "height": 900})
    page.evaluate("""() => Object.defineProperty(window, 'localStorage', {
        configurable: true, get() { throw new DOMException('Restricted', 'SecurityError'); }
    })""")
    page.locator("#toggle").click()
    expect(page.locator("#shell.shell--collapsed")).to_be_visible()
    page.locator('#side a[href="/clients"]').click()
    expect(page.locator("h1")).to_have_text("Clientes")
    expect(page.locator("#shell.shell--collapsed")).to_be_visible()
    page.evaluate("delete window.localStorage")
    page.locator("#toggle").click()


def run_suite(args: argparse.Namespace) -> None:
    out_dir = Path(args.screenshots)
    out_dir.mkdir(parents=True, exist_ok=True)
    base = args.url.rstrip("/")

    with sync_playwright() as p:
        launch_kwargs: dict = {"headless": True}
        ms_pw = Path.home() / "AppData" / "Local" / "ms-playwright"
        if ms_pw.exists():
            candidates = sorted(
                ms_pw.glob("chromium_headless_shell-*/chrome-headless-shell-win64/chrome-headless-shell.exe"),
                reverse=True,
            )
            if candidates:
                launch_kwargs["executable_path"] = str(candidates[0])
        if os.environ.get("CHROMIUM_PATH"):
            launch_kwargs["executable_path"] = os.environ["CHROMIUM_PATH"]
        browser = p.chromium.launch(**launch_kwargs)
        context = browser.new_context(viewport={"width": 1440, "height": 900})
        page = context.new_page()
        page.set_default_timeout(10000)

        # --- Login ---
        page.goto(f"{base}/login", wait_until="networkidle")
        check_a11y_and_overflow(page, "login-1440")
        page.fill('input[name="email"]', args.email)
        page.fill('input[name="password"]', args.password)
        page.click('form[action="/login"] button')
        page.wait_for_url(f"{base}/**", timeout=10000)
        page.wait_for_load_state("networkidle")

        check_workspace_shell(page, base)
        page.set_viewport_size({"width": 1440, "height": 900})

        nojs_ctx = browser.new_context(viewport={"width": 360, "height": 640}, java_script_enabled=False)
        nojs_page = nojs_ctx.new_page()
        nojs_page.goto(f"{base}/login")
        nojs_page.fill('input[name="email"]', args.email)
        nojs_page.fill('input[name="password"]', args.password)
        nojs_page.click('form[action="/login"] button')
        nojs_page.locator('#side a[href="/clients"]').click()
        expect(nojs_page.locator("h1")).to_have_text("Clientes")
        expect(nojs_page.locator('#clients-filters button[type="submit"]')).to_be_visible()
        nojs_page.locator('#clients-filters input[name="q"]').fill("Cliente 0140")
        nojs_page.locator('#clients-filters button[type="submit"]').click()
        expect(nojs_page.locator("#clients-results")).to_contain_text("Cliente 0140")
        nojs_page.goto(f"{base}/clients")
        nojs_page.get_by_role("link", name="Ver ficha").last.scroll_into_view_if_needed()
        assert nojs_page.evaluate("window.scrollY") > 0, "expected document scrolling without JavaScript"

        # --- Visual & Responsive Matrix (Light + Dark + 320/390/768/1440 + reflow) ---
        for path, name in [
            ("/dashboard", "dashboard"),
            ("/team", "team"),
            ("/clients", "clients"),
            ("/appointments", "agenda"),
            ("/billing", "billing"),
            ("/campaigns", "campaigns"),
            ("/alerts", "alerts"),
            ("/catalog", "catalog"),
            ("/templates", "templates"),
        ]:
            page.goto(f"{base}{path}", wait_until="networkidle")
            if name in ("dashboard", "team", "clients", "agenda", "billing"):
                expect(page.locator('form[hx-trigger*="change"] button[type="submit"]').first).to_be_hidden()
            check_a11y_and_overflow(page, f"{name}-1440-light")
            assert page.locator(".badge").evaluate_all("""badges =>
                badges.every(badge => ['none', 'normal'].includes(getComputedStyle(badge, '::before').content))
            """), f"{name}: badge has a decorative dot"
            check_axe(page, name)
            if name in ("dashboard", "team", "clients", "agenda", "billing"):
                page.screenshot(path=str(out_dir / f"{name}_1440_light.png"), full_page=False)

        # Dark mode toggle & persistence
        page.locator("#theme").click()
        page.goto(f"{base}/dashboard", wait_until="networkidle")
        assert page.evaluate("() => document.documentElement.dataset.theme") == "dark", "dark theme did not persist"
        check_axe(page, "dashboard-dark")
        page.screenshot(path=str(out_dir / "dashboard_1440_dark.png"), full_page=False)
        page.goto(f"{base}/team", wait_until="networkidle")
        page.screenshot(path=str(out_dir / "team_1440_dark.png"), full_page=False)
        # Switch back to light for remaining captures
        page.locator("#theme").click()

        # Narrow reflow only. Real browser zoom requires a separate check.
        for path in ["/dashboard", "/team", "/clients", "/appointments", "/billing"]:
            page.set_viewport_size({"width": 720, "height": 450})
            page.goto(f"{base}{path}", wait_until="networkidle")
            check_a11y_and_overflow(page, f"{path}-reflow-720w")
        page.set_viewport_size({"width": 1440, "height": 900})

        # Responsive viewport sweep (all 9 required viewports)
        for w, h in VIEWPORTS:
            page.set_viewport_size({"width": w, "height": h})
            paths = ["/dashboard", "/team", "/clients", "/appointments", "/billing"] if w in (320, 390, 768, 1440) else ["/dashboard", "/appointments", "/billing"]
            for path in paths:
                page.goto(f"{base}{path}", wait_until="networkidle")
                check_a11y_and_overflow(page, f"{path}-{w}x{h}")
            if w == 390 and h == 844:
                page.goto(f"{base}/dashboard", wait_until="networkidle")
                page.screenshot(path=str(out_dir / "dashboard_390.png"), full_page=False)
                page.goto(f"{base}/team", wait_until="networkidle")
                page.screenshot(path=str(out_dir / "team_390.png"), full_page=False)
            if w == 320 and h == 800:
                page.goto(f"{base}/billing", wait_until="networkidle")
                page.screenshot(path=str(out_dir / "billing_320.png"), full_page=False)
            if w == 768 and h == 1024:
                page.goto(f"{base}/appointments", wait_until="networkidle")
                page.screenshot(path=str(out_dir / "agenda_768.png"), full_page=False)

        page.set_viewport_size({"width": 1440, "height": 900})

        # Closed navigation must not obscure content or accept focus after resize.
        page.set_viewport_size({"width": 390, "height": 844})
        expect(page.locator("#side")).to_be_hidden()
        expect(page.locator("#toggle")).to_have_attribute("aria-expanded", "false")
        more = page.locator("#mobile-more")
        more.click()
        expect(page.locator("#side [data-close-nav]")).to_be_focused()
        expect(page.locator("main[inert]")).to_have_count(1)
        expect(page.locator(".mobile-nav[inert]")).to_have_count(1)
        page.keyboard.press("Escape")
        expect(more).to_be_focused()
        expect(page.locator("#side")).to_be_hidden()
        more.click()
        page.set_viewport_size({"width": 1440, "height": 900})
        expect(page.locator("#drawer-backdrop")).to_be_hidden()
        expect(page.locator("#side [data-close-nav]")).to_be_hidden()
        expect(page.locator("main[inert]")).to_have_count(0)

        # --- Journey 0: Desktop sidebar collapse & Command Palette (Ctrl+K) ---
        page.goto(f"{base}/dashboard", wait_until="networkidle")
        expanded_toggle = page.locator("#toggle").bounding_box()
        brand = page.locator("#side .brand").bounding_box()
        sidebar = page.locator("#side").bounding_box()
        assert expanded_toggle["x"] >= brand["x"] + brand["width"]
        assert expanded_toggle["x"] + expanded_toggle["width"] <= sidebar["x"] + sidebar["width"]
        page.locator("#toggle").click()
        expect(page.locator("#shell.shell--collapsed")).to_be_visible()
        expect(page.locator("#side")).to_be_visible()
        toggle_box = page.locator("#toggle").bounding_box()
        logo_box = page.locator("#side .brand__mark").bounding_box()
        assert toggle_box["y"] >= logo_box["y"] + logo_box["height"] + 12, "expand control needs space below the logo"
        page.wait_for_function("""() => {
            const box = document.querySelector('#side a[href="/dashboard"]').getBoundingClientRect();
            return Math.abs(box.width - box.height) <= 1;
        }""")
        page.locator("#toggle").focus()
        page.locator("#toggle").click()
        expect(page.locator("#toggle")).to_be_focused()
        expect(page.locator("#shell:not(.shell--collapsed)")).to_be_visible()

        page.keyboard.press("Control+k")
        cmd_dlg = page.locator("#command-dialog")
        expect(cmd_dlg).to_be_visible()
        cmd_dlg.locator("[data-cmd-input]").fill("Catálogo")
        page.keyboard.press("Enter")
        page.wait_for_url(f"{base}/catalog", timeout=10000)
        expect(page.locator("h1")).to_have_text("Catálogo")

        # --- Journey 0b: Visual Agenda timegrid slot click + Week/List views ---
        page.goto(f"{base}/dashboard", wait_until="networkidle")
        page.evaluate("window.agendaNavigationProbe = true")
        page.locator('#side a[href="/"]').click()
        expect(page.locator(".cal-grid.cal-grid--positioned")).to_be_visible()
        assert page.evaluate("window.agendaNavigationProbe === true"), "expected boosted navigation"
        slots = page.locator(".cal-col-body").first.locator(".cal-slot")
        assert slots.evaluate_all("rows => new Set(rows.map(el => el.offsetTop)).size") == slots.count()
        first_slot = slots.first
        first_slot.click()
        dlg0 = page.locator("#modal-dialog")
        expect(dlg0).to_be_visible()
        expect(dlg0.locator('input[name="start_time"]')).to_have_value("07:00")
        expect(dlg0.locator('[name="filter_professional_id"]')).to_have_value("0")
        expect(dlg0.locator('[name="professional_id"]')).not_to_have_value("0")
        dlg0.locator("[data-dialog-close]").first.click()
        expect(dlg0).to_be_hidden()
        page.goto(f"{base}/appointments?view=week", wait_until="networkidle")
        expect(page.locator(".cal-week")).to_be_visible()
        page.goto(f"{base}/appointments?view=list", wait_until="networkidle")
        check_a11y_and_overflow(page, "agenda-list-1440")

        # --- Journey 1: Team Reference Screen (invalid, dirty cancel, create, focus, filter+edit, 10x cycle) ---
        page.goto(f"{base}/team", wait_until="networkidle")
        opener = page.locator('a[data-focus-key="team-add-btn"]')
        team_count = page.locator("#team-count")
        before_count = int(team_count.inner_text().strip())
        dlg = page.locator("#modal-dialog")
        confirm_dlg = page.locator("#confirm-dialog")
        table = page.locator("#team-table")

        # 10 open/close cycles verify zero duplicate listeners
        for _ in range(10):
            opener.click()
            expect(dlg).to_be_visible()
            page.keyboard.press("Escape")
            expect(dlg).to_be_hidden()

        # Open modal, capture screenshot, verify dirty close confirmation
        opener.click()
        expect(dlg).to_be_visible()
        expect(dlg.locator('input[name="email"]')).to_be_focused()
        page.screenshot(path=str(out_dir / "team_modal_1440.png"), full_page=False)

        dlg.locator('input[name="email"]').fill("e2e-dirty@estudio.local")
        page.keyboard.press("Escape")
        expect(confirm_dlg).to_be_visible()
        confirm_dlg.locator("[data-dialog-close]").click()
        expect(confirm_dlg).to_be_hidden()
        expect(dlg).to_be_visible()  # Cancel kept dirty modal open

        # Invalid submit: uncheck role -> 400 keeps modal open, email preserved, password cleared, aria-invalid focused
        bad_email = "e2e-invalid@estudio.local"
        dlg.locator('input[name="email"]').fill(bad_email)
        dlg.locator('input[name="password"]').fill("senha-secreta-nao-ecoar-2026")
        dlg.locator('input[name="role_operator"]').uncheck()
        dlg.locator('button[type="submit"]').click()
        expect(dlg).to_be_visible()
        expect(dlg.locator('input[name="email"]')).to_have_value(bad_email)
        expect(dlg.locator('input[name="password"]')).to_have_value("")
        expect(dlg.locator('[aria-invalid="true"]').first).to_be_focused()
        expect(dlg.locator('input[name="role_operator"]')).not_to_be_checked()
        expect(team_count).to_have_text(str(before_count))
        page.screenshot(path=str(out_dir / "team_modal_error_1440.png"), full_page=False)

        # Valid submit (count network POST /team requests -> strictly 1)
        new_email = "e2e-flow-op@estudio.local"
        post_count = 0

        def on_req(req):
            nonlocal post_count
            if req.method == "POST" and req.url.rstrip("/").endswith("/team"):
                post_count += 1

        page.on("request", on_req)
        dlg.locator('input[name="email"]').fill(new_email)
        dlg.locator('input[name="password"]').fill("senha-e2e-longa-segura-2026")
        dlg.locator('input[name="role_operator"]').check()
        dlg.locator('button[type="submit"]').click()

        expect(dlg).to_be_hidden()
        expect(table.get_by_text(new_email, exact=True)).to_have_count(1)
        expect(team_count).to_have_text(str(before_count + 1))
        expect(opener).to_be_focused()
        assert post_count == 1, f"expected strictly 1 POST /team request after 10 cycles, got {post_count}"
        page.reload(wait_until="networkidle")
        expect(table.get_by_text(new_email, exact=True)).to_have_count(1)

        # Active filter + edit member roles drops row coherently while keeping total count
        page.locator('#team-filters select[name="filter_role"]').select_option("operator")
        page.wait_for_load_state("networkidle")
        expect(table.get_by_text(new_email, exact=True)).to_have_count(1)
        row = table.locator("tr", has_text=new_email)
        row.locator("[data-dropdown-toggle]").click()
        row.get_by_role("menuitem", name="Editar permissões").click()
        expect(dlg).to_be_visible()
        dlg.locator('input[name="role_operator"]').uncheck()
        dlg.locator('input[name="role_finance"]').check()
        dlg.locator('button[type="submit"]').click()
        expect(dlg).to_be_hidden()
        expect(table.get_by_text(new_email, exact=True)).to_have_count(0)
        expect(team_count).to_have_text(str(before_count + 1))
        page.remove_listener("request", on_req)

        # Private team search must not enter history or query strings.
        search = page.locator('#team-filters [name="filter_q"]')
        with page.expect_response(lambda r: r.url.endswith("/team/search") and r.request.method == "POST"):
            search.fill("private-filter@example.test")
            search.press("Enter")
        expect(table).to_contain_text("Nenhum membro encontrado")
        assert page.url == f"{base}/team"

        # Change filters in place, then verify the next action uses the refreshed context.
        stamp = (date.today() + timedelta(days=35)).isoformat()
        page.goto(f"{base}/appointments?view=week")
        page.locator('#agenda-filters [name="date"]').fill(stamp)
        add = page.locator('[data-focus-key="agenda-add-btn"]')
        expect(add).to_have_attribute("hx-get", f"/appointments/new?view=week&date={stamp}&professional_id=0")
        staff = page.locator('#agenda-filters [name="professional_id"]').select_option(index=2)[0]
        expect(add).to_have_attribute("hx-get", f"/appointments/new?view=week&date={stamp}&professional_id={staff}")
        add.click()
        expect(dlg.locator('[name="filter_view"]')).to_have_value("week")
        expect(dlg.locator('[name="date"]')).to_have_value(stamp)
        expect(dlg.locator('[name="professional_id"]')).to_have_value(staff)
        page.goto(f"{base}/billing")
        month = (date.today() - timedelta(days=45)).strftime("%Y-%m")
        page.locator('#billing-filters [name="month"]').fill(month)
        sale_add = page.locator('[data-focus-key="billing-add-btn"]')
        expect(sale_add).to_have_attribute("hx-get", f"/sales/new?month={month}&professional_id=0")
        sale_add.click()
        expect(dlg.locator('[name="filter_month"]')).to_have_value(month)
        page.goto(f"{base}/clients")
        page.locator('#clients-filters [name="month"]').fill(stamp[:7])
        expect(page.locator("#clients-header")).to_contain_text(stamp[:7])
        expect(page.locator("#clients-period-notice")).to_contain_text("Mês futuro")
        page.locator('#clients-filters [name="month"]').fill(month)
        expect(page.locator("#clients-header")).to_contain_text(month)
        expect(page.locator("#clients-period-notice")).to_be_empty()

        # --- Journey 2: Two independent comboboxes on /_dev/components ---
        dev_resp = page.goto(f"{base}/_dev/components", wait_until="networkidle")
        if dev_resp is not None and dev_resp.status == 200:
            check_a11y_and_overflow(page, "dev-components-two-comboboxes")
            assert page.locator("#dev-cb-a-input").count() == 1
            assert page.locator("#dev-cb-b-input").count() == 1

        # --- Journey 3: Clients modal (out-of-filter notice) + Sheet detail/edit ---
        page.goto(f"{base}/clients", wait_until="networkidle")
        page.locator('#clients-filters input[name="q"]').fill("zzz-filtro-inexistente")
        page.locator('#clients-filters input[name="q"]').press("Enter")
        page.wait_for_load_state("networkidle")
        page.locator('a[data-focus-key="clients-add-btn"]').click()
        expect(dlg).to_be_visible()
        dlg.locator('input[name="name"]').fill("Camila Playwright E2E")
        dlg.locator('input[name="phone"]').fill("+5592987654321")
        dlg.locator('button[type="submit"]').click()
        expect(dlg).to_be_hidden()
        expect(page.locator("#toast-region")).to_contain_text("fora dos filtros")

        page.locator('#clients-filters input[name="q"]').fill("Camila Playwright")
        page.locator('#clients-filters input[name="q"]').press("Enter")
        page.wait_for_load_state("networkidle")
        sheet = page.locator("#sheet-dialog")
        page.locator("#clients-results").get_by_role("link", name="Ver ficha").first.click()
        expect(sheet).to_be_visible()
        page.screenshot(path=str(out_dir / "client_sheet_1440.png"), full_page=False)
        expect(sheet.locator('input[name="notes"]')).to_have_count(0)
        sections = sheet.get_by_role("navigation", name="Seções da ficha")
        sections.get_by_role("link", name="Histórico", exact=True).click()
        expect(sheet.get_by_text("Cadastro criado", exact=True)).to_be_visible()
        sheet.get_by_role("navigation", name="Filtrar histórico").get_by_role("link", name="Agenda", exact=True).click()
        expect(sheet.get_by_text("Nenhum evento neste filtro.")).to_be_visible()
        expect(page.locator('#clients-filters input[name="q"]')).to_have_value("Camila Playwright")
        sections.get_by_role("link", name="Cadastro", exact=True).click()
        sheet.locator("summary", has_text="Editar cliente").click()
        sheet.locator('input[name="notes"]').fill("Atualizada via sheet Playwright")
        page.once("dialog", lambda dialog: dialog.dismiss())
        sheet.get_by_role("link", name="Resumo", exact=True).click()
        expect(sheet.locator('input[name="notes"]')).to_have_value("Atualizada via sheet Playwright")
        sheet.get_by_role("button", name="Salvar alterações").click()
        expect(sheet).to_contain_text("Atualizada via sheet Playwright")
        page.keyboard.press("Escape")
        expect(sheet).to_be_hidden()

        # --- Journey 4: Combobox out-of-order race, custom validity, keyboard select, Escape order ---
        page.goto(f"{base}/appointments", wait_until="networkidle")
        appt_opener = page.locator('a[data-focus-key="agenda-add-btn"]')
        appt_opener.click()
        expect(dlg).to_be_visible()
        cb_input = dlg.locator("[data-combobox-input]").first
        cb_value = dlg.locator("[data-combobox-value]").first

        # Out-of-order race: delay query "Cliente 001" longer than "Cliente 0140"
        # Hold A without blocking Playwright's synchronous dispatcher.
        held: list[Route] = []

        def handle_lookup(route: Route) -> None:
            post_data = route.request.post_data or ""
            if "Cliente+001" in post_data or "Cliente%20001" in post_data:
                held.append(route)
                return
            route.continue_()

        page.route("**/clients/lookup", handle_lookup)
        with page.expect_request("**/clients/lookup"):
            cb_input.fill("Cliente 001")
        cb_input.fill("Cliente 0140")
        opt_140 = dlg.locator('[data-combobox-option][data-label="Cliente 0140"]')
        expect(opt_140).to_be_visible()
        assert len(held) == 1
        held[0].continue_()
        page.wait_for_load_state("networkidle")
        expect(opt_140).to_be_visible()
        page.unroute("**/clients/lookup", handle_lookup)

        # Keyboard ArrowDown + Enter selects Cliente 0140; Escape closes listbox without closing modal
        cb_input.focus()
        page.keyboard.press("ArrowDown")
        page.keyboard.press("Enter")
        expect(cb_input).to_have_value("Cliente 0140")
        assert cb_value.input_value().isdigit(), "expected numeric client_id after Enter"

        # Editing text after selection invalidates hidden ID & triggers custom validity
        cb_input.fill("Cliente 0140 edit")
        expect(cb_value).to_have_value("")
        is_valid = cb_input.evaluate("el => el.checkValidity()")
        assert not is_valid, "expected edited combobox input to fail custom validity"

        # Re-search & test Escape closes listbox first, modal stays open
        cb_input.fill("Cliente 0140")
        expect(opt_140).to_be_visible()
        page.keyboard.press("Escape")
        expect(dlg.locator("[data-combobox-results]")).to_be_hidden()
        expect(dlg).to_be_visible()

        # Select via click and book appointment
        cb_input.fill("Cliente 0140")
        expect(opt_140).to_be_visible()
        opt_140.click()
        future_day = (date.today() + timedelta(days=5)).isoformat()
        dlg.locator('input[name="date"]').fill(future_day)
        dlg.locator('input[name="start_time"]').fill("09:00")
        dlg.locator('input[name="end_time"]').fill("10:00")
        dlg.locator('input[name="notes"]').fill("Playwright booking ok")
        dlg.locator('button[type="submit"]').click()
        expect(dlg).to_be_hidden()

        page.goto(f"{base}/appointments?date={future_day}", wait_until="networkidle")
        event = page.locator(".cal-event").filter(has_text="Cliente 0140").first
        expect(event).to_be_visible()
        assert event.evaluate("el => el.offsetHeight === Number(el.dataset.heightPx)")
        page.screenshot(path=str(out_dir / "agenda_booked.png"))
        check_axe(page, "agenda-booked")
        page.goto(f"{base}/appointments?view=week&date={future_day}", wait_until="networkidle")
        expect(page.locator(".cal-week .cal-event").filter(has_text="Cliente 0140").first).to_be_visible()
        page.goto(f"{base}/appointments", wait_until="networkidle")
        # Attempt conflicting slot (409) -> modal stays open preserving ALL fields
        appt_opener.click()
        expect(dlg).to_be_visible()
        cb_input = dlg.locator("[data-combobox-input]").first
        cb_input.fill("Cliente 0140")
        opt_140 = dlg.locator('[data-combobox-option][data-label="Cliente 0140"]')
        expect(opt_140).to_be_visible()
        opt_140.click()
        dlg.locator('input[name="date"]').fill(future_day)
        dlg.locator('input[name="start_time"]').fill("09:15")
        dlg.locator('input[name="end_time"]').fill("10:15")
        dlg.locator('input[name="notes"]').fill("Conflito preservado E2E")
        dlg.locator('button[type="submit"]').click()
        expect(dlg).to_be_visible()
        expect(dlg.locator('[role="alert"]')).to_be_visible()
        expect(dlg.locator('input[name="notes"]')).to_have_value("Conflito preservado E2E")
        expect(dlg.locator('input[name="start_time"]')).to_have_value("09:15")
        expect(dlg.locator("[data-combobox-input]").first).to_have_value("Cliente 0140")
        page.keyboard.press("Escape")
        if confirm_dlg.is_visible():
            confirm_dlg.locator("[data-confirm-accept]").click()
        expect(dlg).to_be_hidden()

        # --- Journey 5: Billing modal create + Sheet payment + simulated 500 retry (no duplicate) ---
        page.goto(f"{base}/billing", wait_until="networkidle")
        page.locator('a[data-focus-key="billing-add-btn"]').click()
        expect(dlg).to_be_visible()
        sale_key = dlg.locator('form[action="/sales"] input[name="idempotency_key"]').input_value()
        assert len(sale_key) == 32, f"expected 32-hex sale key, got {sale_key!r}"
        scb = dlg.locator("[data-combobox-input]").first
        scb.fill("Cliente 0140")
        sopt = dlg.locator('[data-combobox-option][data-label="Cliente 0140"]')
        expect(sopt).to_be_visible()
        sopt.click()
        dlg.locator('button[type="submit"]').click()
        expect(dlg).to_be_hidden()

        # Open first sale detail sheet
        page.locator("#sales-results").get_by_role("link", name="Detalhes").first.click()
        expect(sheet).to_be_visible()
        pay_form = sheet.locator('form[action*="/payments"]').first
        pay_key_before = pay_form.locator('input[name="idempotency_key"]').input_value()
        assert len(pay_key_before) == 32

        # Simulate ONE 500 failure on payment endpoint, then retry with same key
        failed_once = False

        def fail_once(route: Route) -> None:
            nonlocal failed_once
            if not failed_once:
                failed_once = True
                route.fulfill(status=500, content_type="text/html", body="simulated error")
                return
            route.continue_()

        page.route("**/installments/*/payments", fail_once)
        pay_form.locator('input[name="amount"]').fill("50,00")
        pay_form.get_by_role("button", name="Receber").click()
        expect(page.locator("#toast-region")).to_contain_text("Não foi possível concluir")
        # Same key preserved in form; retry succeeds and refreshes sheet + summary
        expect(pay_form.locator('input[name="idempotency_key"]')).to_have_value(pay_key_before)
        pay_form.get_by_role("button", name="Receber").click()
        expect(sheet).to_contain_text("R$ 50,00")
        page.unroute("**/installments/*/payments", fail_once)
        page.keyboard.press("Escape")
        expect(sheet).to_be_hidden()

        # --- Journey 6: Owner denied /admin/dashboard and /admin/dashboard/summary ---
        resp_adm = page.goto(f"{base}/admin/dashboard")
        assert resp_adm is not None and resp_adm.status == 403
        resp_adm_sum = page.goto(f"{base}/admin/dashboard/summary")
        assert resp_adm_sum is not None and resp_adm_sum.status == 403

        # --- Journey 7: Dashboard self-polling stops when ready ---
        if args.fixture_worker:
            poll_hits = 0

            def count_poll(req):
                nonlocal poll_hits
                if "/dashboard/summary" in req.url:
                    poll_hits += 1

            page.on("request", count_poll)
            page.goto(f"{base}/dashboard", wait_until="networkidle")
            expect(page.locator('#dashboard-summary[data-poll="true"]')).to_be_visible()
            tick = p.request.new_context().post(args.fixture_worker)
            assert tick.status == 204
            # Wait for next 5s poll to transition to ready (data-poll removed)
            expect(page.locator('#dashboard-summary:not([data-poll="true"])')).to_be_visible(timeout=12000)
            expect(page.locator('#dashboard-summary [data-metric="billed"]')).to_have_text("R$ 150,00")
            assert page.locator("#dashboard-summary *").evaluate_all("""elements =>
                elements.every(element => !getComputedStyle(element).backgroundImage.includes('gradient'))
            """), "dashboard contains a gradient"
            assert poll_hits > 0
            check_axe(page, "dashboard-ready")
            page.screenshot(path=str(out_dir / "dashboard_ready.png"))
            for width in (320, 390):
                page.set_viewport_size({"width": width, "height": 844})
                check_a11y_and_overflow(page, f"ready-{width}")
                expect(page.locator("#side")).to_be_hidden()
                page.screenshot(path=str(out_dir / f"dashboard_ready_{width}.png"))
            page.set_viewport_size({"width": 1440, "height": 900})
            hits_when_ready = poll_hits
            # Confirm ZERO further polling requests occur in the next 6 seconds
            page.wait_for_timeout(6000)
            assert poll_hits == hits_when_ready, f"dashboard kept polling after ready: before={hits_when_ready} after={poll_hits}"
            page.remove_listener("request", count_poll)

        context.close()

        # --- Journey 8: No-JS COMPLETE booking AND sale ---
        nojs_page.set_viewport_size({"width": 1280, "height": 800})

        # Complete appointment booking without JS
        nojs_page.goto(f"{base}/appointments/new")
        assert nojs_page.locator("form[action='/appointments'] select[name='client_id']").count() == 1
        nojs_date = (date.today() + timedelta(days=9)).isoformat()
        nojs_page.get_by_role("button", name="Próximos clientes").click()
        expect(nojs_page.get_by_role("button", name="Clientes anteriores")).to_be_visible()
        nojs_page.get_by_role('searchbox').fill("Cliente 0140")
        nojs_page.get_by_role("button", name="Buscar clientes").click()
        assert "0140" not in nojs_page.url
        nojs_page.locator("select[name='client_id']").select_option(label="Cliente 0140")
        nojs_page.fill("input[name='date']", nojs_date)
        nojs_page.fill("input[name='start_time']", "14:00")
        nojs_page.fill("input[name='end_time']", "15:00")
        nojs_page.fill("input[name='notes']", "No-JS booking persisted")
        nojs_page.click("form[action='/appointments'] button[type='submit']")
        nojs_page.wait_for_load_state("load")
        assert f"date={nojs_date}" in nojs_page.url, f"expected redirect to {nojs_date}, got {nojs_page.url}"
        expect(nojs_page.locator("#agenda-results")).to_contain_text("14:00")

        # Complete sale creation without JS
        nojs_page.goto(f"{base}/sales/new")
        key_val = nojs_page.locator("form[action='/sales'] input[name='idempotency_key']").input_value()
        assert len(key_val) == 32
        nojs_page.get_by_role("button", name="Próximos clientes").click()
        expect(nojs_page.get_by_role("button", name="Clientes anteriores")).to_be_visible()
        nojs_page.get_by_role('searchbox').fill("Cliente 0140")
        nojs_page.get_by_role("button", name="Buscar clientes").click()
        assert "0140" not in nojs_page.url
        nojs_page.locator("select[name='client_id']").select_option(label="Cliente 0140")
        nojs_page.click("form[action='/sales'] button[type='submit']")
        nojs_page.wait_for_load_state("load")
        assert "/sales/" in nojs_page.url and not nojs_page.url.endswith("/sales/new"), f"expected redirect to /sales/<id>, got {nojs_page.url}"
        expect(nojs_page.locator("h1")).to_contain_text("Detalhe da venda")
        nojs_page.goto(f"{base}/appointments?date={future_day}")
        expect(nojs_page.locator(".cal-desktop")).to_be_hidden()
        expect(nojs_page.locator(".cal-mobile-card").filter(has_text="Cliente 0140").first).to_be_visible()
        nojs_page.set_viewport_size({"width": 390, "height": 844})
        nojs_page.locator('#side a[href="/clients"]').click()
        expect(nojs_page.locator("h1")).to_contain_text("Clientes")
        nojs_ctx.close()

        browser.close()

    print("Playwright passed, including 720px reflow and HTML booking/sale.")
    print("DB polling test:", "executed" if args.fixture_worker else "skipped")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--url", default=os.environ.get("E2E_URL", "http://127.0.0.1:8090"))
    parser.add_argument("--email", required=True)
    parser.add_argument("--password", required=True)
    parser.add_argument("--screenshots", default="docs/screenshots/after")
    parser.add_argument("--fixture-worker", default="", help=argparse.SUPPRESS)
    args = parser.parse_args()
    run_suite(args)
    return 0


if __name__ == "__main__":
    sys.exit(main())
