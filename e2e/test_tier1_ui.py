"""Tier 1 (Layer 2 — Playwright Headless Chrome UI & Static Architecture) tests.

Verifies end-user browser workflows for F-01 through F-30, F-36, F-38 and the
requirement-specified static architecture boundary contracts F-31 through F-35.
"""

from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any

import pytest

from helpers import (
    METHOD_DEF_RE,
    NATIVE_DIALOG_CALL_RE,
    PageGuard,
    REPO_ROOT,
    ServerProcess,
    UIHelpers,
    make_png,
    parse_mmss_seconds,
    strip_js_comments,
    strip_js_comments_and_strings,
    unique_email,
    unique_title,
)

pytestmark = pytest.mark.tier1


# ---------------------------------------------------------------------------
# Layer 2 UI Happy-Path Tests (Real Headless Google Chrome)
# ---------------------------------------------------------------------------


def test_ui_auth_demo_login_header_and_logout(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    # Unauthenticated visit renders AuthView (F-05)
    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    expect(ui.auth_email_input()).to_be_visible(timeout=8000)
    expect(ui.auth_password_input()).to_be_visible()

    # Demo account login using alias "examine" / "password" (F-02, F-04)
    ui.login_ui("examine", "password")

    # Header-only nav + zero external CDN tags (F-26, F-32)
    ui.audit_header_only_nav(expected_email="examine@example.com")
    ui.audit_zero_external_cdn_tags()
    expect(ui.board_switcher()).to_be_visible()
    expect(ui.new_board_button()).to_be_visible()
    expect(ui.filters_toggle_button()).to_be_visible()

    # Logout via header button (F-03)
    with page.expect_response(
        lambda r: "/api/auth/logout" in r.url and r.request.method == "POST",
        timeout=8000,
    ) as resp_info:
        ui.logout_button().click()
    assert resp_info.value.status == 200
    expect(ui.auth_email_input()).to_be_visible(timeout=8000)


def test_ui_register_new_user_and_switch_boards(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    email = unique_email("uireg")
    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.register_ui(email, "password123", name="UI Tester")

    # Seed two boards via API for this user and verify header board switching (F-09, F-26)
    api = standard_server.client(auth_mode="cookie")
    assert api.login(email, "password123").status == 200
    b1_title = unique_title("BoardOne")
    b2_title = unique_title("BoardTwo")
    b1 = api.post(
        "/api/boards", json_body={"title": b1_title, "default_columns": True}
    ).json()
    b2 = api.post(
        "/api/boards", json_body={"title": b2_title, "default_columns": True}
    ).json()
    c1_title = unique_title("CardInOne")
    c2_title = unique_title("CardInTwo")
    assert (
        api.post(
            f"/api/columns/{b1['columns'][0]['id']}/cards", json_body={"title": c1_title}
        ).status
        == 201
    )
    assert (
        api.post(
            f"/api/columns/{b2['columns'][0]['id']}/cards", json_body={"title": c2_title}
        ).status
        == 201
    )

    page.reload(wait_until="networkidle")
    ui.select_board_by_title(b1_title)
    expect(page.get_by_text(c1_title)).to_be_visible(timeout=8000)

    ui.select_board_by_title(b2_title)
    expect(page.get_by_text(c2_title)).to_be_visible(timeout=8000)


def test_ui_rich_card_markdown_color_emoji_links_images_tasks_and_relations(
    standard_server: ServerProcess,
    guarded_page: tuple[Any, PageGuard],
    tmp_path: Path,
) -> None:
    from playwright.sync_api import expect

    # Seed user, board, 2 columns, 2 cards + relation via Layer 1 API
    api = standard_server.client(auth_mode="cookie")
    email = unique_email("uirich")
    assert api.register(email, "password123").status == 201
    board_data = api.post(
        "/api/boards", json_body={"title": "Rich UI Board", "default_columns": True}
    ).json()
    col_id = board_data["columns"][0]["id"]

    c1_title = unique_title("RichCard")
    c2_title = unique_title("LinkedTarget")
    c1 = api.post(
        f"/api/columns/{col_id}/cards",
        json_body={
            "title": c1_title,
            "description": "# Sprint Spec\n\n**Important** [Guide](https://example.com/guide)",
            "color": "steel",
            "emoji": "🚀",
            "emojis": ["🚀"],
        },
    ).json()["card"]
    c2 = api.post(
        f"/api/columns/{col_id}/cards",
        json_body={"title": c2_title, "color": "sage"},
    ).json()["card"]
    assert (
        api.post(
            f"/api/cards/{c1['id']}/links",
            json_body={"title": "API Reference", "url": "https://example.org/api"},
        ).status
        == 201
    )
    t1 = api.post(
        f"/api/cards/{c1['id']}/tasks", json_body={"title": "Root Task Alpha"}
    ).json()["task"]
    assert (
        api.post(
            f"/api/cards/{c1['id']}/tasks",
            json_body={"parent_id": t1["id"], "title": "Child Subtask Beta"},
        ).status
        == 201
    )
    assert (
        api.post(
            f"/api/cards/{c1['id']}/relations",
            json_body={"target_card_id": c2["id"], "type": "blocks"},
        ).status
        == 201
    )

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui(email, "password123")

    # Open RichCard detail modal
    modal = ui.open_card_detail(c1_title)

    # Markdown Preview (F-15)
    preview_tab = ui.markdown_preview_tab(modal)
    if preview_tab.count() > 0 and preview_tab.is_visible():
        preview_tab.click()
    guide_link = modal.get_by_role("link", name="Guide")
    expect(guide_link).to_be_visible(timeout=5000)
    assert guide_link.get_attribute("target") == "_blank"
    assert "noopener" in (guide_link.get_attribute("rel") or "").lower()

    # Structured Hyperlink visible & safe (F-16)
    api_ref = modal.get_by_role("link", name="API Reference")
    expect(api_ref).to_be_visible(timeout=5000)
    assert api_ref.get_attribute("target") == "_blank"
    assert "noopener" in (api_ref.get_attribute("rel") or "").lower()

    # Per-card color picker interaction (F-18)
    navy_swatch = ui.color_swatch(modal, "navy")
    expect(navy_swatch).to_be_visible(timeout=5000)
    with page.expect_response(
        lambda r: f"/api/cards/{c1['id']}" in r.url and r.request.method == "PATCH",
        timeout=8000,
    ) as color_resp:
        navy_swatch.click()
    assert color_resp.value.status == 200
    assert api.get(f"/api/cards/{c1['id']}").json()["card"]["color"] == "navy"

    # Offline emoji picker interaction (F-17)
    emoji_btn = ui.emoji_picker_trigger(modal)
    if emoji_btn.count() > 0 and emoji_btn.is_visible():
        emoji_btn.click()
        # Verify at least one Spanish category or emoji button renders offline
        expect(
            modal.get_by_text(re.compile(r"Estado|Prioridad|Trabajo|Comunicación|Símbolos|✅|🔥", re.I)).first
        ).to_be_visible(timeout=5000)

    # Upload valid PNG image via input[type="file"] & verify rendered <img> (F-13, F-14)
    img_file = tmp_path / "preview_upload.png"
    img_file.write_bytes(make_png(4, 4, (36, 63, 99)))
    with page.expect_response(
        lambda r: f"/api/cards/{c1['id']}/attachments" in r.url and r.request.method == "POST",
        timeout=8000,
    ) as up_resp:
        ui.file_upload_input(modal).set_input_files(str(img_file))
    assert up_resp.value.status == 201
    uploaded_img = modal.locator('img[src*="/api/attachments/"]').first
    expect(uploaded_img).to_be_visible(timeout=5000)
    page.wait_for_function(
        """() => {
          const imgs = Array.from(document.querySelectorAll('img[src*="/api/attachments/"]'));
          return imgs.some(i => i.complete && i.naturalWidth > 0);
        }""",
        timeout=5000,
    )

    # Task tree visible + checkbox toggle updates backend progress (F-19, F-20)
    expect(modal.get_by_text("Root Task Alpha")).to_be_visible(timeout=5000)
    expect(modal.get_by_text("Child Subtask Beta")).to_be_visible(timeout=5000)
    with page.expect_response(
        lambda r: "/tasks/" in r.url and r.request.method == "PATCH",
        timeout=8000,
    ) as task_resp:
        ui.task_checkboxes(modal).first.click()
    assert task_resp.value.status == 200
    summary = api.get(f"/api/cards/{c1['id']}/tasks").json()["task_summary"]
    assert summary["completed"] >= 1

    # Relations display & jump-to-card navigation (F-22)
    rel_link = modal.get_by_text(c2_title).first
    expect(rel_link).to_be_visible(timeout=5000)
    rel_link.click()
    expect(ui.card_detail_modal()).to_contain_text(c2_title, timeout=5000)


def test_ui_header_filter_bar_and_clear(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    api = standard_server.client(auth_mode="cookie")
    email = unique_email("uifilt")
    assert api.register(email, "password123").status == 201
    board_data = api.post(
        "/api/boards", json_body={"title": "Filter UI Board", "default_columns": True}
    ).json()
    col_id = board_data["columns"][0]["id"]

    match_title = unique_title("ZephyrRocket")
    other_title = unique_title("PlainOther")
    assert (
        api.post(
            f"/api/columns/{col_id}/cards",
            json_body={"title": match_title, "color": "navy"},
        ).status
        == 201
    )
    assert (
        api.post(
            f"/api/columns/{col_id}/cards",
            json_body={"title": other_title, "color": "amber"},
        ).status
        == 201
    )

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui(email, "password123")

    expect(page.get_by_text(match_title)).to_be_visible(timeout=8000)
    expect(page.get_by_text(other_title)).to_be_visible(timeout=8000)

    # Toggle horizontal FilterBar from header (F-21, F-26)
    ui.filters_toggle_button().click()
    search_input = ui.filter_search_input()
    expect(search_input).to_be_visible(timeout=5000)
    search_input.fill("ZephyrRocket")

    expect(page.get_by_text(match_title)).to_be_visible(timeout=5000)
    expect(page.get_by_text(other_title)).to_be_hidden(timeout=5000)

    # Clear filters restores both cards
    clear_btn = ui.filter_clear_button()
    if clear_btn.count() > 0 and clear_btn.is_visible():
        clear_btn.click()
    else:
        search_input.fill("")
    expect(page.get_by_text(other_title)).to_be_visible(timeout=5000)


def test_ui_custom_confirm_dialog_cancel_and_delete(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    api = standard_server.client(auth_mode="cookie")
    email = unique_email("uidlg")
    assert api.register(email, "password123").status == 201
    board_data = api.post(
        "/api/boards", json_body={"title": "Dialog Board", "default_columns": True}
    ).json()
    col_id = board_data["columns"][0]["id"]
    card_title = unique_title("ConfirmDeleteCard")
    card = api.post(
        f"/api/columns/{col_id}/cards", json_body={"title": card_title}
    ).json()["card"]

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui(email, "password123")

    modal = ui.open_card_detail(card_title)
    del_btn = modal.get_by_role(
        "button", name=re.compile(r"eliminar tarjeta|borrar tarjeta|delete card|^eliminar$", re.I)
    ).last
    expect(del_btn).to_be_visible(timeout=5000)

    # 1. Click Delete -> custom alertdialog opens -> Cancel preserves card (F-28)
    del_btn.click()
    confirm_dlg = ui.alert_dialog()
    expect(confirm_dlg).to_be_visible(timeout=5000)
    assert guard.native_dialogs == []
    ui.confirm_dialog_cancel(confirm_dlg).click()
    assert api.get(f"/api/cards/{card['id']}").status == 200

    # 2. Click Delete again -> Confirm deletes card & triggers toast (F-27, F-28)
    del_btn.click()
    confirm_dlg = ui.alert_dialog()
    expect(confirm_dlg).to_be_visible(timeout=5000)
    with page.expect_response(
        lambda r: f"/api/cards/{card['id']}" in r.url and r.request.method == "DELETE",
        timeout=8000,
    ) as del_resp:
        ui.confirm_dialog_accept(confirm_dlg).click()
    assert del_resp.value.status == 200
    assert api.get(f"/api/cards/{card['id']}").status == 404
    expect(ui.toasts().first).to_be_visible(timeout=5000)


def test_ui_accelerated_session_warning_extend_and_logout_now(
    fast_idle_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    page, guard = guarded_page
    guard.set_base_url(fast_idle_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(fast_idle_server.base_url, wait_until="networkidle")
    ui.login_ui("examine", "password")

    # Wait for warning dialog (~3s idle) and extend session (F-06, F-07)
    warn_dlg = ui.session_warning_dialog()
    expect(warn_dlg).to_be_visible(timeout=8000)
    secs = parse_mmss_seconds(warn_dlg.inner_text())
    assert 0 < secs <= 4

    with page.expect_response(
        lambda r: "/api/auth/extend" in r.url and r.request.method == "POST",
        timeout=5000,
    ) as ext_resp:
        ui.session_extend_button(warn_dlg).click()
    assert ext_resp.value.status == 200
    expect(warn_dlg).to_be_hidden(timeout=3000)

    # Next warning cycle -> click "Cerrar sesión ahora" logs out immediately (F-07)
    expect(warn_dlg).to_be_visible(timeout=8000)
    with page.expect_response(
        lambda r: "/api/auth/logout" in r.url and r.request.method == "POST",
        timeout=5000,
    ) as out_resp:
        ui.session_logout_now_button(warn_dlg).click()
    assert out_resp.value.status == 200
    expect(ui.auth_email_input()).to_be_visible(timeout=5000)


# ---------------------------------------------------------------------------
# Static Architecture Contract Tests (F-31 through F-35, PROJECT.md §6)
# ---------------------------------------------------------------------------


def test_static_f31_atomic_modular_backend_architecture() -> None:
    go_mod = REPO_ROOT / "go.mod"
    assert go_mod.is_file(), "go.mod must exist at repository root"
    go_mod_text = go_mod.read_text(encoding="utf-8")
    assert "module trello-rustico" in go_mod_text
    assert not re.search(r"^\s*require\b", go_mod_text, re.MULTILINE), (
        "go.mod must have ZERO external dependencies (no require directives)"
    )

    required_pkgs = (
        "config",
        "domain",
        "store",
        "auth",
        "board",
        "card",
        "attachment",
        "tasktree",
        "relation",
        "filter",
        "httpapi",
    )
    internal_dir = REPO_ROOT / "internal"
    for pkg in required_pkgs:
        pkg_dir = internal_dir / pkg
        assert pkg_dir.is_dir(), f"Missing required backend package directory: internal/{pkg}"
        non_test_go = [
            f for f in pkg_dir.glob("*.go") if not f.name.endswith("_test.go")
        ]
        assert non_test_go, f"Package internal/{pkg} has no non-test .go files"

    # internal/domain imports stdlib only (zero internal/* imports)
    for go_file in (internal_dir / "domain").glob("*.go"):
        if go_file.name.endswith("_test.go"):
            continue
        content = go_file.read_text(encoding="utf-8")
        assert '"trello-rustico/internal/' not in content, (
            f"internal/domain/{go_file.name} must not import other internal packages"
        )

    # Pure domain/store/service packages must not depend on net/http
    for pkg in (
        "domain",
        "store",
        "board",
        "card",
        "attachment",
        "tasktree",
        "relation",
        "filter",
    ):
        for go_file in (internal_dir / pkg).glob("*.go"):
            if go_file.name.endswith("_test.go"):
                continue
            content = go_file.read_text(encoding="utf-8")
            assert '"net/http"' not in content, (
                f"Service package internal/{pkg}/{go_file.name} must not import net/http"
            )


def test_static_f32_atomic_modular_frontend_architecture() -> None:
    for sub in ("core", "app", "ui"):
        d = REPO_ROOT / "web" / "js" / sub
        assert d.is_dir(), f"Missing frontend layer directory: web/js/{sub}"
        assert list(d.glob("*.js")), f"Frontend layer web/js/{sub} has no .js files"

    index_html = REPO_ROOT / "web" / "index.html"
    assert index_html.is_file(), "web/index.html must exist"
    html = index_html.read_text(encoding="utf-8")
    assert 'type="module"' in html or "type='module'" in html, (
        "web/index.html must load Native ES Modules (type=\"module\")"
    )
    external_tags = re.findall(
        r"""<(?:script|link)\b[^>]+(?:src|href)=["']https?://""", html, re.I
    )
    assert external_tags == [], f"External CDN tags in web/index.html: {external_tags}"

    pkg_json = REPO_ROOT / "web" / "package.json"
    if pkg_json.is_file():
        pkg = json.loads(pkg_json.read_text(encoding="utf-8"))
        assert pkg.get("type") == "module"
        assert not pkg.get("dependencies"), f"Forbidden npm dependencies: {pkg.get('dependencies')}"
        assert not pkg.get("devDependencies"), (
            f"Forbidden npm devDependencies: {pkg.get('devDependencies')}"
        )


def test_static_f33_render_only_ui_and_dom_free_core() -> None:
    core_dir = REPO_ROOT / "web" / "js" / "core"
    ui_dir = REPO_ROOT / "web" / "js" / "ui"
    js_root = REPO_ROOT / "web" / "js"

    # 1. web/js/core/*.js: DOM-free and no ../ui/ or ../app/ imports
    core_dom_re = re.compile(
        r"\b(?:document|window|HTMLElement|localStorage|sessionStorage)\b"
    )
    core_bad_import_re = re.compile(
        r"""(?:from\s+|import\s*\(\s*)['"][^'"]*(?:^|/)(?:ui|app)(?:/|['"])"""
    )
    for js_file in sorted(core_dir.glob("*.js")):
        raw = js_file.read_text(encoding="utf-8")
        no_comments_strings = strip_js_comments_and_strings(raw)
        no_comments = strip_js_comments(raw)
        m_dom = core_dom_re.search(no_comments_strings)
        assert not m_dom, (
            f"DOM-free violation in {js_file.relative_to(REPO_ROOT)}: found {m_dom.group(0)!r}"
        )
        m_imp = core_bad_import_re.search(no_comments)
        assert not m_imp, (
            f"Forbidden ui/app import in {js_file.relative_to(REPO_ROOT)}: {m_imp.group(0)!r}"
        )

    # 2. web/js/ui/*.js: strictly render-only
    ui_forbidden_patterns = [
        ("fetch(", re.compile(r"(?<![.\w$])fetch\s*\(")),
        ("XMLHttpRequest", re.compile(r"\bXMLHttpRequest\b")),
        ("localStorage", re.compile(r"\blocalStorage\b")),
        ("sessionStorage", re.compile(r"\bsessionStorage\b")),
        ("document.cookie", re.compile(r"\bdocument\s*\.\s*cookie\b")),
        ("setInterval(", re.compile(r"(?<![.\w$])setInterval\s*\(")),
        ("setTimeout(", re.compile(r"(?<![.\w$])setTimeout\s*\(")),
    ]
    ui_bad_import_re = re.compile(
        r"""(?:from\s+|import\s*\(\s*)['"][^'"]*(?:/core/(?:httpClient|authService|boardService|sessionGuard|store)(?:\.js)?|/app(?:/|['"]))"""
    )
    for js_file in sorted(ui_dir.glob("*.js")):
        raw = js_file.read_text(encoding="utf-8")
        no_comments_strings = strip_js_comments_and_strings(raw)
        no_comments = strip_js_comments(raw)
        for label, pat in ui_forbidden_patterns:
            assert not pat.search(no_comments_strings), (
                f"Render-only violation in {js_file.relative_to(REPO_ROOT)}: forbidden {label}"
            )
        m_imp = ui_bad_import_re.search(no_comments)
        assert not m_imp, (
            f"Forbidden service/app import in {js_file.relative_to(REPO_ROOT)}: {m_imp.group(0)!r}"
        )

    # 3. Entire web/js/**/*.js: zero native alert(/confirm(/prompt(
    for js_file in sorted(js_root.rglob("*.js")):
        raw = js_file.read_text(encoding="utf-8")
        cleaned = strip_js_comments_and_strings(raw)
        for lineno, line in enumerate(cleaned.splitlines(), start=1):
            if NATIVE_DIALOG_CALL_RE.search(line) and not METHOD_DEF_RE.search(line):
                pytest.fail(
                    f"Forbidden native alert/confirm/prompt in "
                    f"{js_file.relative_to(REPO_ROOT)}:{lineno}: {line.strip()!r}"
                )


def test_static_f34_unit_tests_for_every_backend_module() -> None:
    internal_dir = REPO_ROOT / "internal"
    assert internal_dir.is_dir()
    checked = 0
    for pkg_dir in sorted(p for p in internal_dir.iterdir() if p.is_dir()):
        go_files = list(pkg_dir.glob("*.go"))
        if not go_files:
            continue
        checked += 1
        test_files = list(pkg_dir.glob("*_test.go"))
        assert test_files, f"Backend package internal/{pkg_dir.name} is missing *_test.go unit tests"
    assert checked >= 11, f"Expected >= 11 internal packages with unit tests, found {checked}"


def test_static_f35_unit_tests_for_every_frontend_module() -> None:
    tests_dir = REPO_ROOT / "web" / "tests"
    assert tests_dir.is_dir(), "web/tests/ directory must exist"
    assert (tests_dir / "architecture.test.js").is_file(), (
        "web/tests/architecture.test.js must exist"
    )
    test_files = sorted(tests_dir.glob("*.test.js"))
    assert test_files, "web/tests/ must contain *.test.js files"

    all_test_sources = "\n".join(
        f.read_text(encoding="utf-8", errors="replace") for f in test_files
    )
    core_files = sorted((REPO_ROOT / "web" / "js" / "core").glob("*.js"))
    assert core_files, "web/js/core/ must contain logic modules"
    for core_file in core_files:
        stem = core_file.stem
        direct_test = tests_dir / f"{stem}.test.js"
        imported = f"/core/{core_file.name}" in all_test_sources or f"core/{stem}" in all_test_sources
        assert direct_test.is_file() or imported, (
            f"Frontend core module web/js/core/{core_file.name} has no matching unit test in web/tests/"
        )
