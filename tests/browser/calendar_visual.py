"""Fixed day geometry and optional screenshot comparison. Only synthetic records."""
import os
import sys
from pathlib import Path

from playwright.sync_api import sync_playwright, expect
from e2e import check_axe, check_a11y_and_overflow


def compare(path, reference):
    from PIL import Image, ImageChops
    with Image.open(path) as actual, Image.open(reference) as expected:
        assert actual.size == expected.size, path.name
        delta = ImageChops.difference(actual.convert("RGB"), expected.convert("RGB"))
        changed = sum(delta.convert("L").histogram()[12:])
        if changed > 100:
            delta.save(path.with_suffix(".diff.png"))
            raise AssertionError(f"{path.name}: {changed} changed pixels")


def run(base, output):
    output.mkdir(parents=True, exist_ok=True)
    baseline = os.getenv("VISUAL_BASELINE")
    if baseline and Path(baseline).resolve() == output.resolve():
        raise ValueError("Screenshot output must differ from the baseline directory")
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
        page = browser.new_page(locale="pt-BR", timezone_id="America/Manaus",
                                reduced_motion="reduce", color_scheme="light")
        page.goto(base + "/login")
        page.fill('input[name="email"]', os.environ["FIXTURE_LOGIN"])
        page.fill('input[name="password"]', os.environ["FIXTURE_PASSWORD"])
        page.click('form[action="/login"] button')
        page.wait_for_url(base + "/**")
        page.goto(base + "/appointments?date=2032-06-16", wait_until="networkidle")
        for width, height, theme in [(1440, 900, "light"), (390, 844, "light"),
                                     (320, 740, "light"), (1440, 900, "dark")]:
            page.set_viewport_size({"width": width, "height": height})
            if theme == "dark":
                page.locator("#theme").click()
            expect(page.locator("html")).to_have_attribute("data-theme", theme)
            name = f"dense_{width}_{theme}"
            check_a11y_and_overflow(page, name)
            cards = page.locator(".cal-event:visible" if width > 900 else ".cal-mobile-card:visible")
            expect(cards).to_have_count(25)
            assert cards.evaluate_all("""items => {
                const boxes = items.map(item => item.getBoundingClientRect());
                return boxes.every((a,i) => boxes.slice(i+1).every(b =>
                    a.right <= b.left || b.right <= a.left ||
                    a.bottom <= b.top || b.bottom <= a.top));
            }"""), f"{name}: overlapping events"
            path = output / (name + ".png")
            page.screenshot(path=path, animations="disabled")
            if baseline:
                compare(path, Path(baseline) / path.name)
            check_axe(page, name)
        short = page.locator(".cal-event--compact").first
        short.focus()
        page.keyboard.press("Enter")
        sheet = page.locator("#sheet-dialog")
        expect(sheet).to_be_visible()
        expect(sheet).to_contain_text("Lara Nunes")
        page.keyboard.press("Escape")
        expect(sheet).to_be_hidden()
        expect(short).to_be_focused()
        browser.close()


if __name__ == "__main__":
    run(sys.argv[1], Path(sys.argv[2]))
