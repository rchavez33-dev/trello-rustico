"""Tier 4 — Real-World End-to-End Application Scenarios (Scenarios 1–6).

Executes all 6 multi-step realistic user journeys defined in TEST_INFRA.md §4
across real compiled trello-server processes and real headless Google Chrome.
"""

from __future__ import annotations

import json
import re
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any, Callable

import pytest

from helpers import (
    PageGuard,
    RELATION_INVERSES,
    REPO_ROOT,
    ServerProcess,
    UIHelpers,
    XSS_MARKDOWN,
    XSS_TITLE,
    assert_error_envelope,
    assert_security_headers,
    flatten_tasks,
    make_jpeg,
    make_png,
    make_svg_payload,
    parse_mmss_seconds,
    strip_js_comments_and_strings,
    unique_email,
    unique_title,
)

pytestmark = pytest.mark.tier4


# ---------------------------------------------------------------------------
# Scenario 1 — Full Product Sprint Lifecycle (Headless Chrome + API)
# ---------------------------------------------------------------------------


def test_scenario_1_full_product_sprint_lifecycle(
    standard_server: ServerProcess,
    guarded_page: tuple[Any, PageGuard],
    tmp_path: Path,
) -> None:
    from playwright.sync_api import expect

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    # 1. Demo login ("examine" / "password") in real headless Chrome
    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui("examine", "password")
    ui.audit_header_only_nav(expected_email="examine@example.com")

    # 2. Create sprint board & columns via demo API session, then switch into it in Chrome header
    api = standard_server.client(auth_mode="cookie")
    assert api.login("examine", "password").status == 200
    sprint_title = unique_title("SprintLifecycle")
    b_res = api.post(
        "/api/boards",
        json_body={
            "title": sprint_title,
            "description": "End-to-end sprint lifecycle board",
            "default_columns": False,
        },
    ).json()
    bid = b_res["board"]["id"]
    col_todo = api.post(f"/api/boards/{bid}/columns", json_body={"title": "Por hacer"}).json()["column"]
    col_doing = api.post(f"/api/boards/{bid}/columns", json_body={"title": "En curso"}).json()["column"]
    col_done = api.post(f"/api/boards/{bid}/columns", json_body={"title": "Hecho"}).json()["column"]

    # Create two rich sprint cards + 3-level task tree + structured link + relation
    c_main_title = unique_title("CheckoutAPI")
    c_dep_title = unique_title("PaymentGateway")
    c_main = api.post(
        f"/api/columns/{col_todo['id']}/cards",
        json_body={
            "title": c_main_title,
            "description": "# Checkout Spec\n\n- **Idempotent** retries\n- See [RFC](https://example.com/rfc)",
            "color": "steel",
            "emoji": "🚀",
            "emojis": ["🚀", "⚡"],
        },
    ).json()["card"]
    c_dep = api.post(
        f"/api/columns/{col_doing['id']}/cards",
        json_body={"title": c_dep_title, "color": "sage", "emoji": "🔒", "emojis": ["🔒"]},
    ).json()["card"]
    assert (
        api.post(
            f"/api/cards/{c_main['id']}/links",
            json_body={"title": "Design Doc", "url": "https://example.org/design"},
        ).status
        == 201
    )
    t1 = api.post(f"/api/cards/{c_main['id']}/tasks", json_body={"title": "L1 Backend"}).json()["task"]
    t2 = api.post(
        f"/api/cards/{c_main['id']}/tasks",
        json_body={"parent_id": t1["id"], "title": "L2 Validation"},
    ).json()["task"]
    assert (
        api.post(
            f"/api/cards/{c_main['id']}/tasks",
            json_body={"parent_id": t2["id"], "title": "L3 Unit tests"},
        ).status
        == 201
    )
    assert (
        api.post(
            f"/api/cards/{c_main['id']}/relations",
            json_body={"target_card_id": c_dep["id"], "type": "blocks"},
        ).status
        == 201
    )

    # 3. Reload Chrome & select the Sprint board via header switcher
    page.reload(wait_until="networkidle")
    ui.select_board_by_title(sprint_title)
    expect(page.get_by_text(c_main_title)).to_be_visible(timeout=8000)
    expect(page.get_by_text(c_dep_title)).to_be_visible(timeout=8000)

    # 4. Open card detail modal -> switch color to navy, preview Markdown, upload PNG, toggle subtask
    modal = ui.open_card_detail(c_main_title)

    with page.expect_response(
        lambda r: f"/api/cards/{c_main['id']}" in r.url and r.request.method == "PATCH",
        timeout=8000,
    ) as col_patch:
        ui.color_swatch(modal, "navy").click()
    assert col_patch.value.status == 200

    preview_tab = ui.markdown_preview_tab(modal)
    if preview_tab.count() > 0 and preview_tab.is_visible():
        preview_tab.click()
    expect(modal.get_by_role("link", name="RFC")).to_be_visible(timeout=5000)
    expect(modal.get_by_role("link", name="Design Doc")).to_be_visible(timeout=5000)

    png_path = tmp_path / "sprint_cover.png"
    png_path.write_bytes(make_png(8, 8, (36, 63, 99)))
    with page.expect_response(
        lambda r: f"/api/cards/{c_main['id']}/attachments" in r.url and r.request.method == "POST",
        timeout=8000,
    ) as up_resp:
        ui.file_upload_input(modal).set_input_files(str(png_path))
    assert up_resp.value.status == 201
    att_id = up_resp.value.json()["attachment"]["id"]
    assert api.patch(f"/api/cards/{c_main['id']}", json_body={"cover_attachment_id": att_id}).status == 200

    # Toggle a subtask checkbox in the 3-level tree
    expect(modal.get_by_text("L1 Backend")).to_be_visible(timeout=5000)
    expect(modal.get_by_text("L2 Validation")).to_be_visible(timeout=5000)
    expect(modal.get_by_text("L3 Unit tests")).to_be_visible(timeout=5000)
    with page.expect_response(
        lambda r: "/tasks/" in r.url and r.request.method == "PATCH", timeout=8000
    ) as t_resp:
        ui.task_checkboxes(modal).last.click()
    assert t_resp.value.status == 200

    # Jump-to-card navigation via relation link
    modal.get_by_text(c_dep_title).first.click()
    expect(ui.card_detail_modal()).to_contain_text(c_dep_title, timeout=5000)

    # 5. Reload page -> confirm persistence, then apply header FilterBar
    page.reload(wait_until="networkidle")
    ui.select_board_by_title(sprint_title)
    expect(page.get_by_text(c_main_title)).to_be_visible(timeout=8000)

    ui.filters_toggle_button().click()
    search = ui.filter_search_input()
    expect(search).to_be_visible(timeout=5000)
    search.fill(c_main_title)
    expect(page.get_by_text(c_main_title)).to_be_visible(timeout=5000)
    expect(page.get_by_text(c_dep_title)).to_be_hidden(timeout=5000)

    # Clear filter
    clear_btn = ui.filter_clear_button()
    if clear_btn.count() > 0 and clear_btn.is_visible():
        clear_btn.click()
    else:
        search.fill("")
    expect(page.get_by_text(c_dep_title)).to_be_visible(timeout=5000)

    # 6. Move c_main to "Hecho" and delete c_dep via custom confirmation <dialog>
    assert (
        api.post(
            f"/api/cards/{c_main['id']}/move",
            json_body={"target_column_id": col_done["id"], "position": 0},
        ).status
        == 200
    )

    dep_modal = ui.open_card_detail(c_dep_title)
    del_btn = dep_modal.get_by_role(
        "button", name=re.compile(r"eliminar tarjeta|borrar tarjeta|delete card|^eliminar$", re.I)
    ).last
    del_btn.click()
    confirm_dlg = ui.alert_dialog()
    expect(confirm_dlg).to_be_visible(timeout=5000)
    with page.expect_response(
        lambda r: f"/api/cards/{c_dep['id']}" in r.url and r.request.method == "DELETE",
        timeout=8000,
    ) as del_resp:
        ui.confirm_dialog_accept(confirm_dlg).click()
    assert del_resp.value.status == 200
    assert api.get(f"/api/cards/{c_dep['id']}").status == 404
    expect(ui.toasts().first).to_be_visible(timeout=5000)


# ---------------------------------------------------------------------------
# Scenario 2 — Multi-User Team Isolation & Security Gauntlet
# ---------------------------------------------------------------------------


def test_scenario_2_multi_user_isolation_and_security_gauntlet(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    email_a = unique_email("team_a")
    email_b = unique_email("team_b")

    # 1. Register User A and User B concurrently
    def _reg(email: str):
        c = standard_server.client(auth_mode="cookie")
        r = c.register(email, "password123")
        assert r.status == 201
        return c

    with ThreadPoolExecutor(max_workers=2) as pool:
        cA, cB = list(pool.map(_reg, [email_a, email_b]))

    # 2. User A populates private workspace
    bA = cA.post("/api/boards", json_body={"title": "Private A", "default_columns": True}).json()
    colA = bA["columns"][0]["id"]
    cardA1 = cA.post(
        f"/api/columns/{colA}/cards",
        json_body={"title": "Confidential A1", "color": "burgundy"},
    ).json()["card"]
    cardA2 = cA.post(
        f"/api/columns/{colA}/cards",
        json_body={"title": "Confidential A2", "color": "plum"},
    ).json()["card"]
    attA = cA.upload_file(
        f"/api/cards/{cardA1['id']}/attachments", filename="secret.png", data=make_png()
    ).json()["attachment"]
    taskA = cA.post(
        f"/api/cards/{cardA1['id']}/tasks", json_body={"title": "Secret Subtask"}
    ).json()["task"]
    relA = cA.post(
        f"/api/cards/{cardA1['id']}/relations",
        json_body={"target_card_id": cardA2["id"], "type": "blocks"},
    ).json()["relation"]

    # 3. User B builds own workspace and launches IDOR gauntlet against User A (all -> 404)
    bB = cB.post("/api/boards", json_body={"title": "Team B", "default_columns": True}).json()
    colB = bB["columns"][0]["id"]
    cardB = cB.post(
        f"/api/columns/{colB}/cards",
        json_body={"title": XSS_TITLE, "description": XSS_MARKDOWN},
    ).json()["card"]

    for method, path, payload in [
        ("GET", f"/api/boards/{bA['board']['id']}", None),
        ("PATCH", f"/api/boards/{bA['board']['id']}", {"title": "Pwned"}),
        ("DELETE", f"/api/boards/{bA['board']['id']}", None),
        ("PATCH", f"/api/columns/{colA}", {"title": "Pwned"}),
        ("GET", f"/api/cards/{cardA1['id']}", None),
        ("PATCH", f"/api/cards/{cardA1['id']}", {"title": "Pwned"}),
        ("DELETE", f"/api/cards/{cardA1['id']}", None),
        ("POST", f"/api/cards/{cardB['id']}/move", {"target_column_id": colA, "position": 0}),
        ("GET", f"/api/attachments/{attA['id']}", None),
        ("DELETE", f"/api/cards/{cardA1['id']}/attachments/{attA['id']}", None),
        ("PATCH", f"/api/cards/{cardA1['id']}/tasks/{taskA['id']}", {"completed": True}),
        ("POST", f"/api/cards/{cardB['id']}/relations", {"target_card_id": cardA1["id"], "type": "blocks"}),
        ("DELETE", f"/api/cards/{cardA1['id']}/relations/{relA['id']}", None),
    ]:
        assert_error_envelope(cB.request(method, path, json_body=payload), 404, "NOT_FOUND")

    assert_error_envelope(
        cB.upload_file(f"/api/cards/{cardA1['id']}/attachments", filename="x.png", data=make_png()),
        404,
        "NOT_FOUND",
    )

    # 4. User B attempts CSRF-less mutation (403), SVG-as-PNG (415), javascript:/data: links (422)
    cB_nocsrf = cB.clone(auth_mode="cookie_no_csrf")
    assert_error_envelope(
        cB_nocsrf.post("/api/boards", json_body={"title": "No CSRF"}), 403, "FORBIDDEN"
    )
    assert_error_envelope(
        cB.upload_file(
            f"/api/cards/{cardB['id']}/attachments",
            filename="spoof.png",
            data=make_svg_payload(),
            content_type="image/png",
        ),
        415,
        "UNSUPPORTED_IMAGE_TYPE",
    )
    for bad_url in ("javascript:window.__xss=1", "data:text/html,<script>alert(1)</script>"):
        assert_error_envelope(
            cB.post(f"/api/cards/{cardB['id']}/links", json_body={"title": "Bad", "url": bad_url}),
            422,
            {"INVALID_URL", "VALIDATION_ERROR"},
        )

    # 5. Verify stored XSS payload in User B's card is neutralized in real headless Chrome
    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui(email_b, "password123")

    modal = ui.open_card_detail("Card")
    preview_tab = ui.markdown_preview_tab(modal)
    if preview_tab.count() > 0 and preview_tab.is_visible():
        preview_tab.click()
    expect(modal.get_by_role("link", name="Safe Docs")).to_be_visible(timeout=5000)
    audit = ui.audit_xss_dom()
    assert len(audit["externalAnchors"]) >= 1


# ---------------------------------------------------------------------------
# Scenario 3 — Live Accelerated Session Inactivity Workflow (Headless Chrome)
# ---------------------------------------------------------------------------


def test_scenario_3_live_accelerated_session_inactivity_workflow(
    fast_idle_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    page, guard = guarded_page
    guard.set_base_url(fast_idle_server.base_url)
    ui = UIHelpers(page)

    # 1. Login in headless Chrome on fast_idle_server (-idle-warning=3 -idle-grace=3)
    with guard.allow_http_error_statuses({401}):
        page.goto(fast_idle_server.base_url, wait_until="networkidle")
    ui.login_ui("examine", "password")

    # Also acquire an independent Bearer token to prove backend 401 SESSION_EXPIRED
    bearer_probe = fast_idle_server.client(auth_mode="bearer")
    assert bearer_probe.login("examine", "password").status == 200

    # 2. Wait for non-dismissible inactivity warning dialog (~3s idle)
    warn_dlg = ui.session_warning_dialog()
    expect(warn_dlg).to_be_visible(timeout=8000)
    expect(ui.session_extend_button(warn_dlg)).to_be_visible()
    expect(ui.session_logout_now_button(warn_dlg)).to_be_visible()

    secs_1 = parse_mmss_seconds(warn_dlg.inner_text())
    assert 0 < secs_1 <= 4, f"Unexpected initial grace countdown: {secs_1}s"

    # 3. Passive mousemove, Shift, Escape MUST NOT dismiss the warning dialog
    page.mouse.move(120, 120)
    page.mouse.move(320, 220)
    page.keyboard.press("Shift")
    page.keyboard.press("Escape")
    expect(warn_dlg).to_be_visible()

    # Reactively observe live downward tick without hardcoded sleep
    observed_tick = False
    if secs_1 >= 2:
        page.wait_for_function(
            """(prevSecs) => {
              const dlgs = Array.from(document.querySelectorAll('dialog[open], [role="alertdialog"], [role="dialog"]'));
              for (const d of dlgs) {
                const m = (d.innerText || '').match(/\\b(\\d{2}):(\\d{2})\\b/);
                if (m) {
                  const s = parseInt(m[1], 10) * 60 + parseInt(m[2], 10);
                  if (s < prevSecs && s >= 1) return true;
                }
              }
              return false;
            }""",
            arg=secs_1,
            timeout=2000,
        )
        observed_tick = True
        expect(warn_dlg).to_be_visible()

    # 4. Click "Continuar sesión" -> POST /api/auth/extend 200 & dialog closes
    with page.expect_response(
        lambda r: "/api/auth/extend" in r.url and r.request.method == "POST",
        timeout=5000,
    ) as ext_resp:
        ui.session_extend_button(warn_dlg).click()
    assert ext_resp.value.status == 200
    expect(warn_dlg).to_be_hidden(timeout=3000)

    # Confirm authenticated session continues working after extend
    me_status = page.evaluate(
        "async () => (await fetch('/api/auth/me', {credentials:'same-origin'})).status"
    )
    assert me_status == 200

    # 5. Second idle cycle: wait for warning dialog again and let it reach 00:00 -> auto-logout
    with guard.allow_http_error_statuses({401}):
        expect(warn_dlg).to_be_visible(timeout=8000)
        if not observed_tick:
            t2 = parse_mmss_seconds(warn_dlg.inner_text())
            page.wait_for_function(
                """(prev) => {
                  const d = document.querySelector('dialog[open], [role="alertdialog"]');
                  if (!d) return true;
                  const m = (d.innerText || '').match(/\\b(\\d{2}):(\\d{2})\\b/);
                  return m ? (parseInt(m[1], 10) * 60 + parseInt(m[2], 10)) < prev : false;
                }""",
                arg=t2,
                timeout=2500,
            )

        # Wait for automatic logout back to AuthView
        expect(ui.auth_email_input()).to_be_visible(timeout=8000)
        expect(warn_dlg).to_be_hidden(timeout=3000)

        body_text = page.locator("body").inner_text()
        assert re.search(
            r"expir|inactividad|sesión.*(cerr|expir|caduc)|session.*expired",
            body_text,
            re.I,
        ), f"Expected expiration notice after auto-logout, got: {body_text[:400]!r}"

        # Browser session rejected with 401
        api_res = page.evaluate(
            """async () => {
              const r = await fetch('/api/boards', {credentials:'same-origin'});
              return r.status;
            }"""
        )
        assert api_res == 401

    # Independent Bearer token from step 1 has now exceeded 6s idle -> 401 SESSION_EXPIRED
    r_exp = bearer_probe.get("/api/boards")
    assert_error_envelope(r_exp, 401, "SESSION_EXPIRED")


# ---------------------------------------------------------------------------
# Scenario 4 — Complex Task-Tree & Dependency Graph Workflow
# ---------------------------------------------------------------------------


def test_scenario_4_complex_task_tree_and_dependency_graph(
    standard_server: ServerProcess,
) -> None:
    c = standard_server.client(auth_mode="bearer")
    assert c.register(unique_email("graph"), "password123").status == 201
    b = c.post(
        "/api/boards", json_body={"title": "Dependency Graph", "default_columns": True}
    ).json()
    bid = b["board"]["id"]
    col_id = b["columns"][0]["id"]

    # Create 5 project cards
    cards = {}
    for key, color in [
        ("A", "navy"),
        ("B", "steel"),
        ("C", "sage"),
        ("D", "amber"),
        ("E", "plum"),
    ]:
        cards[key] = c.post(
            f"/api/columns/{col_id}/cards",
            json_body={"title": f"Milestone {key}", "color": color},
        ).json()["card"]

    # Create all 5 relation types across the 5 cards
    edges = [
        ("A", "B", "blocks"),
        ("B", "C", "blocks"),
        ("C", "D", "depends_on"),
        ("D", "E", "parent_of"),
        ("A", "E", "relates_to"),
        ("B", "E", "duplicates"),
    ]
    for src_k, dst_k, rtype in edges:
        r = c.post(
            f"/api/cards/{cards[src_k]['id']}/relations",
            json_body={"target_card_id": cards[dst_k]["id"], "type": rtype},
        )
        assert r.status == 201, f"Edge {src_k}-[{rtype}]->{dst_k} failed: {r.status} {r.text}"

    # Verify inverse projections on target cards
    for src_k, dst_k, rtype in edges:
        in_rels = c.get(f"/api/cards/{cards[dst_k]['id']}/relations").json()["relations"]
        assert any(
            rel["direction"] == "incoming"
            and rel["display_type"] == RELATION_INVERSES[rtype]
            and rel["related_card"]["id"] == cards[src_k]["id"]
            for rel in in_rels
        ), f"Missing inverse projection {RELATION_INVERSES[rtype]} on {dst_k}"

    # Attempt 3-node directed cycle C -> A via blocks -> 422 RELATION_CYCLE
    assert_error_envelope(
        c.post(
            f"/api/cards/{cards['C']['id']}/relations",
            json_body={"target_card_id": cards["A"]["id"], "type": "blocks"},
        ),
        422,
        "RELATION_CYCLE",
    )

    # Construct depth-10 task chain on Card A + verify depth 11 rejected
    cid_a = cards["A"]["id"]
    chain_ids: list[str] = []
    parent_id = None
    for depth in range(1, 11):
        payload: dict[str, Any] = {"title": f"Step {depth}"}
        if parent_id is not None:
            payload["parent_id"] = parent_id
        r = c.post(f"/api/cards/{cid_a}/tasks", json_body=payload)
        assert r.status == 201
        tid = r.json()["task"]["id"]
        chain_ids.append(tid)
        parent_id = tid

    assert_error_envelope(
        c.post(
            f"/api/cards/{cid_a}/tasks",
            json_body={"parent_id": chain_ids[-1], "title": "Step 11 Illegal"},
        ),
        422,
        {"TASK_CYCLE", "VALIDATION_ERROR"},
    )

    # Reparent cycle (root under child) -> 422 TASK_CYCLE
    assert_error_envelope(
        c.post(
            f"/api/cards/{cid_a}/tasks/{chain_ids[0]}/move",
            json_body={"new_parent_id": chain_ids[2], "position": 0},
        ),
        422,
        "TASK_CYCLE",
    )

    # Cascade-complete subtree starting at depth 6 (depths 6..10 = 5 of 10 tasks = 50%)
    r_cas = c.patch(
        f"/api/cards/{cid_a}/tasks/{chain_ids[5]}",
        json_body={"completed": True, "cascade_children": True},
    )
    assert r_cas.status == 200
    assert r_cas.json()["task_summary"] == {"total": 10, "completed": 5, "percent": 50}

    # Combine task_status + relation_type + related_to filters
    r_filt = c.get(
        f"/api/boards/{bid}/cards",
        params={
            "task_status": "pending",
            "relation_type": "blocks",
            "related_to": cards["B"]["id"],
        },
    )
    assert r_filt.status == 200
    assert [x["id"] for x in r_filt.json()["cards"]] == [cid_a]

    # Complete entire tree via root cascade -> 100%, moves from pending to completed
    r_all = c.patch(
        f"/api/cards/{cid_a}/tasks/{chain_ids[0]}",
        json_body={"completed": True, "cascade_children": True},
    )
    assert r_all.status == 200
    assert r_all.json()["task_summary"] == {"total": 10, "completed": 10, "percent": 100}
    r_filt_done = c.get(
        f"/api/boards/{bid}/cards",
        params={
            "task_status": "completed",
            "relation_type": "blocks",
            "related_to": cards["B"]["id"],
        },
    )
    assert [x["id"] for x in r_filt_done.json()["cards"]] == [cid_a]


# ---------------------------------------------------------------------------
# Scenario 5 — Minimalist Border-Line UI, Header-Only Menu & Feedback Audit
# ---------------------------------------------------------------------------


def test_scenario_5_minimalist_border_line_header_and_feedback_audit(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    # 1. Login as seeded demo user and audit visual system on 1440x900 desktop viewport
    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui("examine", "password")

    # Header-only navigation (zero sidebars), 1px border-line, sober muted navy palette, zero CDN
    ui.audit_header_only_nav(expected_email="examine@example.com")
    ui.audit_border_line_system()
    ui.audit_sober_navy_palette()
    ui.audit_zero_external_cdn_tags()
    assert guard.external_requests == []

    # 2. Seed a disposable card on demo board and verify custom confirmation dialog + toast
    api = standard_server.client(auth_mode="cookie")
    assert api.login("examine", "password").status == 200
    demo_board = api.get("/api/boards").json()["boards"][0]
    snap = api.get(f"/api/boards/{demo_board['id']}").json()
    col_id = snap["columns"][0]["id"]
    temp_title = unique_title("AuditDeleteCard")
    temp_card = api.post(
        f"/api/columns/{col_id}/cards", json_body={"title": temp_title, "color": "navy"}
    ).json()["card"]

    page.reload(wait_until="networkidle")
    modal = ui.open_card_detail(temp_title)
    del_btn = modal.get_by_role(
        "button", name=re.compile(r"eliminar tarjeta|borrar tarjeta|delete card|^eliminar$", re.I)
    ).last
    del_btn.click()

    dlg = ui.alert_dialog()
    expect(dlg).to_be_visible(timeout=5000)
    with page.expect_response(
        lambda r: f"/api/cards/{temp_card['id']}" in r.url and r.request.method == "DELETE",
        timeout=8000,
    ) as del_resp:
        ui.confirm_dialog_accept(dlg).click()
    assert del_resp.value.status == 200
    expect(ui.toasts().first).to_be_visible(timeout=5000)
    assert guard.native_dialogs == []

    # 3. Verify static render-only boundary on web/js/ui/*.js alongside live UI check
    ui_dir = REPO_ROOT / "web" / "js" / "ui"
    assert ui_dir.is_dir()
    for js_file in sorted(ui_dir.glob("*.js")):
        cleaned = strip_js_comments_and_strings(js_file.read_text(encoding="utf-8"))
        for forbidden in (r"(?<![.\w$])fetch\s*\(", r"\bXMLHttpRequest\b", r"\blocalStorage\b", r"\bsessionStorage\b"):
            assert not re.search(forbidden, cleaned), (
                f"Render-only violation in {js_file.name}: {forbidden}"
            )


# ---------------------------------------------------------------------------
# Scenario 6 — Crash-Safe Persistence Across Server Restart
# ---------------------------------------------------------------------------


def test_scenario_6_crash_safe_persistence_across_server_restart(
    restartable_server_factory: Callable[..., ServerProcess],
    guarded_page: tuple[Any, PageGuard],
) -> None:
    from playwright.sync_api import expect

    # 1. Start Server 1 against a dedicated persistent data-dir
    srv1 = restartable_server_factory()
    data_dir = srv1.resolved_data_dir

    c1 = srv1.client(auth_mode="cookie")
    email = unique_email("persist")
    password = "SuperSecretRestartPassword!"
    r_reg = c1.register(email, password, name="Persist User")
    assert r_reg.status == 201
    raw_token = r_reg.json()["token"]

    board_title = unique_title("PersistBoard")
    b = c1.post(
        "/api/boards",
        json_body={
            "title": board_title,
            "description": "Survives SIGTERM restart",
            "default_columns": False,
        },
    ).json()["board"]
    col1 = c1.post(f"/api/boards/{b['id']}/columns", json_body={"title": "Backlog"}).json()["column"]
    col2 = c1.post(f"/api/boards/{b['id']}/columns", json_body={"title": "Shipped"}).json()["column"]

    card1_title = unique_title("PersistAlpha")
    card2_title = unique_title("PersistBeta")
    card1 = c1.post(
        f"/api/columns/{col1['id']}/cards",
        json_body={
            "title": card1_title,
            "description": "# Durable\n\n**Survived restart** 🚀",
            "color": "navy",
            "emoji": "🚀",
            "emojis": ["🚀", "🔒"],
        },
    ).json()["card"]
    card2 = c1.post(
        f"/api/columns/{col2['id']}/cards",
        json_body={"title": card2_title, "color": "sage"},
    ).json()["card"]

    assert (
        c1.post(
            f"/api/cards/{card1['id']}/links",
            json_body={"title": "Spec", "url": "https://example.com/spec"},
        ).status
        == 201
    )
    png_bytes = make_png(5, 5, (36, 63, 99))
    jpg_bytes = make_jpeg()
    att_png = c1.upload_file(
        f"/api/cards/{card1['id']}/attachments", filename="pic.png", data=png_bytes
    ).json()["attachment"]
    att_jpg = c1.upload_file(
        f"/api/cards/{card1['id']}/attachments",
        filename="photo.jpg",
        data=jpg_bytes,
        content_type="image/jpeg",
    ).json()["attachment"]
    assert (
        c1.patch(
            f"/api/cards/{card1['id']}", json_body={"cover_attachment_id": att_png["id"]}
        ).status
        == 200
    )

    t1 = c1.post(f"/api/cards/{card1['id']}/tasks", json_body={"title": "Root Task"}).json()["task"]
    t2 = c1.post(
        f"/api/cards/{card1['id']}/tasks",
        json_body={"parent_id": t1["id"], "title": "Child Task"},
    ).json()["task"]
    assert (
        c1.patch(
            f"/api/cards/{card1['id']}/tasks/{t2['id']}", json_body={"completed": True}
        ).status
        == 200
    )

    rel = c1.post(
        f"/api/cards/{card1['id']}/relations",
        json_body={"target_card_id": card2["id"], "type": "blocks"},
    ).json()["relation"]

    # 2. Verify state.json hygiene on disk: valid JSON, ZERO plaintext password, ZERO raw token
    state_file = data_dir / "state.json"
    assert state_file.is_file(), f"Expected state.json in {data_dir}"
    raw_state = state_file.read_text(encoding="utf-8")
    json.loads(raw_state)  # Must be valid JSON
    assert password not in raw_state, "SECURITY VIOLATION: plaintext password found in state.json!"
    assert raw_token not in raw_state, "SECURITY VIOLATION: raw session token found in state.json!"

    # 3. Clean SIGTERM shutdown (keeping data_dir intact)
    srv1.stop(cleanup_data_dir=False)

    # 4. Restart fresh Server 2 pointing to the exact same data-dir
    srv2 = restartable_server_factory(data_dir=data_dir)
    c2 = srv2.client(auth_mode="cookie")
    r_relogin = c2.login(email, password)
    assert r_relogin.status == 200

    # Verify 100% API data + binary image integrity across restart
    snap = c2.get(f"/api/boards/{b['id']}").json()
    assert snap["board"]["title"] == board_title
    assert len(snap["columns"]) == 2
    assert snap["total_cards"] == 2

    d1 = c2.get(f"/api/cards/{card1['id']}").json()
    assert d1["card"]["title"] == card1_title
    assert d1["card"]["color"] == "navy"
    assert d1["card"]["emoji"] == "🚀"
    assert d1["card"]["emojis"] == ["🚀", "🔒"]
    assert d1["card"]["cover_attachment_id"] == att_png["id"]
    assert len(d1["card"]["links"]) == 1
    assert len(d1["attachments"]) == 2
    assert len(flatten_tasks(d1["tasks"])) == 2
    assert d1["task_summary"] == {"total": 2, "completed": 1, "percent": 50}
    assert any(r["id"] == rel["id"] and r["display_type"] == "blocks" for r in d1["relations"])

    r_png = c2.get(f"/api/attachments/{att_png['id']}")
    assert r_png.status == 200 and r_png.body == png_bytes
    assert_security_headers(r_png, is_attachment=True)

    r_jpg = c2.get(f"/api/attachments/{att_jpg['id']}")
    assert r_jpg.status == 200 and r_jpg.body == jpg_bytes
    assert_security_headers(r_jpg, is_attachment=True)

    # 5. Open restarted Server 2 in real headless Chrome & confirm UI + image render cleanly
    page, guard = guarded_page
    guard.set_base_url(srv2.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(srv2.base_url, wait_until="networkidle")
    ui.login_ui(email, password)
    expect(page.get_by_text(card1_title)).to_be_visible(timeout=8000)
    expect(page.get_by_text(card2_title)).to_be_visible(timeout=8000)

    modal = ui.open_card_detail(card1_title)
    expect(modal.get_by_text("Root Task")).to_be_visible(timeout=5000)
    page.wait_for_function(
        f"""() => {{
          const imgs = Array.from(document.querySelectorAll('img[src*="/api/attachments/{att_png["id"]}"]'));
          return imgs.some(i => i.complete && i.naturalWidth > 0);
        }}""",
        timeout=5000,
    )
