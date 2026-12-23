import sys
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

base, campaign_id, session = sys.argv[1:]
with sync_playwright() as playwright:
    windows_cache = Path.home() / "AppData/Local/ms-playwright"
    candidates = sorted(windows_cache.glob("chromium_headless_shell-*/chrome-headless-shell-win64/chrome-headless-shell.exe"), reverse=True)
    options = {"executable_path": str(candidates[0])} if candidates else {}
    browser = playwright.chromium.launch(**options)
    for width in (360, 1440):
        page = browser.new_page(viewport={"width": width, "height": 900})
        page.context.add_cookies([{"name": "studio", "value": session, "url": base}])
        for path, target, nav in [
            ("/clients", "#clients-results", '[aria-label="Paginação"]'),
            ("/billing", "#sales-results", '[aria-label="Paginação de vendas"]'),
            ("/alerts", "#alerts-panel", '[aria-label="Paginação de alertas"]'),
            ("/campaigns/" + campaign_id, "#campaign-tasks", '[aria-label="Paginação da fila"]'),
            ("/admin/clinics", "#admin-clinics-results", '[aria-label="Paginação de clínicas"]'),
        ]:
            page.goto(base + path)
            first = page.locator(target).inner_text()
            page.evaluate("window.originalShell = document.querySelector('#shell')")
            next_link = page.locator(nav).get_by_role("link", name="Próximo", exact=True)
            expect(next_link).to_be_visible()
            next_link.focus()
            page.keyboard.press("Enter")
            page.wait_for_url("**/*after=*")
            page.wait_for_function("([target, first]) => document.querySelector(target)?.innerText !== first", arg=[target, first])
            assert page.evaluate("window.originalShell === document.querySelector('#shell')")
            previous = page.locator(nav).get_by_role("link", name="Anterior", exact=True)
            expect(previous).to_be_visible()
            page.go_back()
            page.wait_for_function("([target, first]) => document.querySelector(target)?.innerText === first", arg=[target, first])
            page.locator(nav).get_by_role("link", name="Próximo", exact=True).click()
            page.wait_for_url("**/*after=*")
            page.locator(nav).get_by_role("link", name="Anterior", exact=True).click()
            page.wait_for_function("([target, first]) => document.querySelector(target)?.innerText === first", arg=[target, first])
            print(f"{width}px {path}: pagination and browser back passed", flush=True)
        page.goto(base + "/clients")
        search = page.locator('#clients-filters [name="q"]')
        search.fill("Pagination Client")
        with page.expect_response(lambda response: "/clients/search" in response.url and response.request.method == "POST"):
            search.press("Enter")
        expect(page.locator('#clients-results')).not_to_contain_text("Unrelated customer")
        with page.expect_response(lambda response: "/clients/search" in response.url and response.request.method == "POST"):
            page.locator('#clients-status-select').select_option("all")
        expect(page.locator('#clients-status-select')).to_have_value("all")
        expect(page.locator('#clients-results')).not_to_contain_text("Unrelated customer")
        page.locator(".filter-popover summary").click()
        with page.expect_response(lambda response: "/clients/search" in response.url and response.request.method == "POST"):
            page.locator('#clients-filters [name="contact"]').select_option("no_contact")
        with page.expect_response(lambda response: "/clients/search" in response.url and response.request.method == "POST"):
            page.locator('#clients-filters [name="sort"]').select_option("name")
        expect(page.locator('#clients-filters [name="contact"]')).to_have_value("no_contact")
        expect(page.locator('#clients-filters [name="sort"]')).to_have_value("name")
        first = page.locator('#clients-results').inner_text()
        page.locator('#clients-results [aria-label="Paginação"]').get_by_role("button", name="Próximo").click()
        page.wait_for_function("first => document.querySelector('#clients-results')?.innerText !== first", arg=first)
        assert "Pagination" not in page.url
        page.go_back()
        page.wait_for_function("first => document.querySelector('#clients-results')?.innerText === first", arg=first)
        expect(page.locator('#clients-filters [name="q"]')).to_have_value("Pagination Client")
        expect(page.locator('#clients-status-select')).to_have_value("all")
        expect(page.locator('#clients-filters [name="contact"]')).to_have_value("no_contact")
        expect(page.locator('#clients-filters [name="sort"]')).to_have_value("name")
        print(f"{width}px client search: browser back passed", flush=True)
        page.locator('#clients-results [aria-label="Paginação"]').get_by_role("button", name="Próximo").click()
        page.wait_for_function("first => document.querySelector('#clients-results')?.innerText !== first", arg=first)
        second = page.locator('#clients-results').inner_text()
        page.reload()
        page.wait_for_function("second => document.querySelector('#clients-results')?.innerText === second", arg=second)
        assert "Pagination" not in page.url
        assert "Pagination Client" not in page.evaluate("JSON.stringify(history.state)")
        page.go_back()
        page.wait_for_function("first => document.querySelector('#clients-results')?.innerText === first", arg=first, timeout=5000)
        expect(page.locator('#clients-filters [name="q"]')).to_have_value("Pagination Client")
        expect(page.locator('#clients-filters [name="contact"]')).to_have_value("no_contact")
        expect(page.locator('#clients-filters [name="sort"]')).to_have_value("name")
        expect(page.locator('#clients-status-select')).to_have_value("all")
        page.go_forward()
        page.wait_for_function("second => document.querySelector('#clients-results')?.innerText === second", arg=second, timeout=5000)
        expect(page.locator('#clients-filters [name="q"]')).to_have_value("Pagination Client")
        assert "Pagination" not in page.url
        assert "Pagination Client" not in page.evaluate("JSON.stringify(history.state)")
        print(f"{width}px client search: browser forward after reload passed", flush=True)
        page.close()
    browser.close()
