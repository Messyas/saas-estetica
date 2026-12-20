"""Synthetic local care journey including browser handoff and session revocation."""
import io
import os
import sys
from pathlib import Path
from PIL import Image
from playwright.sync_api import sync_playwright, expect
from e2e import check_axe, check_a11y_and_overflow

base = sys.argv[1]
out = os.getenv("E2E_SCREENSHOTS")


def capture(page, name):
    check_a11y_and_overflow(page, name)
    check_axe(page, name)
    if out:
        Path(out).mkdir(parents=True, exist_ok=True)
        page.screenshot(path=str(Path(out) / (name + ".png")))


with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM_PATH"))
    context = browser.new_context(viewport={"width": 1366, "height": 900})
    page = context.new_page()
    page.set_default_timeout(5000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))

    def login():
        page.goto(base + "/login")
        page.fill('[name=email]', os.environ["FIXTURE_LOGIN"])
        page.fill('[name=password]', os.environ["FIXTURE_PASSWORD"])
        page.click('form[action="/login"] button')
        page.goto(base + "/clients/1/care")
        expect(page.locator("h1")).to_have_text("Lia Alves")

    login()
    page.goto(base + "/clients/1")
    expect(page.get_by_text("Nenhuma visita agendada.")).to_be_visible()
    capture(page, "client-overview")
    page.get_by_role("link", name="Atendimento", exact=True).click()
    page.fill('[name=title]', "Região A")
    page.fill('[name=category]', "Acompanhamento")
    page.fill('[name=report]', "Relato restrito")
    page.select_option("[name=prior_status]", "yes")
    page.fill("[name=treatment_1]", "Primeiro ciclo")
    page.get_by_text("Adicionar tratamento anterior").click()
    page.locator("[name=treatment_1]").last.fill("Segundo ciclo")
    page.get_by_text("Adicionar queixa", exact=True).click()
    page.locator('[name=title]').last.fill("Região B")
    page.locator('[name=category]').last.fill("Avaliação")
    page.get_by_text("Salvar anamnese").click()
    expect(page.locator(".care-link")).to_have_count(2)
    page.locator(".care-link").filter(has_text="Região A").click()
    expect(page.get_by_text("Segundo ciclo", exact=True)).to_be_visible()
    page.get_by_text("Registrar evolução").click()
    page.fill('[name=comment]', "Nota restrita")
    page.select_option('[name=satisfaction]', "4")
    page.get_by_text("Registrar no histórico").click()
    expect(page.get_by_text("Nota restrita")).to_be_visible()
    capture(page, "care-desktop")
    page.set_viewport_size({"width": 390, "height": 844})
    capture(page, "care-mobile")
    page.get_by_text("Antes e depois", exact=False).first.click()
    photo = io.BytesIO()
    Image.new("RGB", (120, 120), "white").save(photo, "PNG")
    page.fill("[name=caption]", "Perfil sintético")
    page.set_input_files('[name=photos]', [
        {"name": f"{i}.png", "mimeType": "image/png", "buffer": photo.getvalue()} for i in range(2)
    ])
    page.check("[name=authorized]")
    page.get_by_text("Adicionar à galeria").click()
    expect(page.locator("#care-gallery")).to_have_attribute("open", "")
    expect(page.locator(".care-gallery img")).to_have_count(2, timeout=30000)
    assert "thumb=1" in page.locator(".care-gallery img").first.get_attribute("src")
    for box in page.locator("[data-compare] input").all():
        box.check()
    expect(page.locator(".care-pair img")).to_have_count(2)
    for photo_node in page.locator(".care-pair img").all():
        photo_node.scroll_into_view_if_needed()
        assert photo_node.evaluate("async img => { await img.decode(); return img.naturalWidth === 120; }")
    other = context.new_page()
    other.goto(base + "/clients/1/care")
    page.locator("summary").filter(has_text="Documentos").click()
    page.fill("[name=document]", "Termo de teste")
    page.get_by_text("Passar para assinatura").click()
    expect(page.locator("h1")).to_have_text("Revise o documento")
    expect(page.locator("#shell")).to_have_count(0)
    assert "restrit" not in page.content()
    other.reload()
    expect(other).to_have_url(base + "/login")
    page.set_viewport_size({"width": 768, "height": 1024})
    capture(page, "care-signing")
    page.fill("[name=signer]", "Lia Alves")
    canvas = page.locator("canvas").bounding_box()
    page.mouse.move(canvas["x"] + 40, canvas["y"] + 30)
    page.mouse.down()
    page.mouse.move(canvas["x"] + 160, canvas["y"] + 95, steps=12)
    page.mouse.up()
    page.get_by_text("Confirmar e assinar").click()
    expect(page.locator("h1")).to_contain_text("registrada")
    assert page.request.get(base + "/signing").status == 404
    login()
    page.locator(".care-link").filter(has_text="Região A").click()
    page.locator("summary").filter(has_text="Documentos").click()
    expect(page.get_by_text("Aceito por Lia Alves")).to_be_visible()
    no_js = browser.new_context(java_script_enabled=False, viewport={"width": 390, "height": 844})
    basic = no_js.new_page()
    basic.goto(base + "/login")
    basic.fill("[name=email]", os.environ["FIXTURE_LOGIN"])
    basic.fill("[name=password]", os.environ["FIXTURE_PASSWORD"])
    basic.click('form[action="/login"] button')
    basic.goto(base + "/clients/1")
    expect(basic.get_by_text("Nenhuma visita agendada.")).to_be_visible()
    expect(basic.get_by_text("Relato restrito")).to_have_count(0)
    basic.get_by_role("link", name="Atendimento", exact=True).click()
    basic.locator("summary").filter(has_text="Nova anamnese").click()
    basic.locator("[name=title]").first.fill("Sem script")
    basic.locator("[name=category]").first.fill("Avaliação")
    basic.get_by_text("Salvar anamnese").click()
    expect(basic.locator(".care-link")).to_have_count(3)
    basic.get_by_text("Somente leitura", exact=True).click()
    expect(basic.locator(".care form:has(button:not(:disabled))")).to_have_count(0)
    no_js.close()
    assert not errors, errors
    browser.close()
