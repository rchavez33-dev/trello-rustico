"""Tier 3 — Pairwise Cross-Feature Combination Tests.

Verifies interactions across multiple features simultaneously:
- Moving rich cards with tasks, images, links, colors, emojis, and relations
- Multi-criteria combined AND filters with live task-state mutations
- Atomic cascade deletions (card / column / board) pruning relations & unlinking disk files
- Concurrent multi-user parallel API operations via ThreadPoolExecutor
- Session extend during active editing in headless Chrome
- Markdown referencing uploaded attachment + external links + emojis in headless Chrome
- Independent concurrent Cookie vs Bearer sessions for the same user
"""

from __future__ import annotations

import re
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any

import pytest

from helpers import (
    PageGuard,
    ServerProcess,
    UIHelpers,
    assert_error_envelope,
    flatten_tasks,
    make_jpeg,
    make_png,
    unique_email,
    unique_title,
)

pytestmark = pytest.mark.tier3


def _count_upload_files(data_dir: Path) -> set[str]:
    uploads = data_dir / "uploads"
    if not uploads.is_dir():
        return set()
    return {
        str(p.relative_to(uploads))
        for p in uploads.rglob("*")
        if p.is_file()
    }


def _setup_board_two_cols(server: ServerProcess) -> tuple[Any, dict, str, str]:
    c = server.client(auth_mode="cookie")
    assert c.register(unique_email("t3"), "password123").status == 201
    b = c.post(
        "/api/boards", json_body={"title": "Combo Board", "default_columns": False}
    ).json()["board"]
    col1 = c.post(f"/api/boards/{b['id']}/columns", json_body={"title": "Col 1"}).json()["column"]["id"]
    col2 = c.post(f"/api/boards/{b['id']}/columns", json_body={"title": "Col 2"}).json()["column"]["id"]
    return c, b, col1, col2


# ---------------------------------------------------------------------------
# 1. Moving Rich Card Preserves All Child Entities & Relations
# ---------------------------------------------------------------------------


def test_move_rich_card_preserves_all_children(standard_server: ServerProcess) -> None:
    c, _, col1, col2 = _setup_board_two_cols(standard_server)

    rich = c.post(
        f"/api/columns/{col1}/cards",
        json_body={
            "title": "Rich Movable 🚀",
            "description": "# Spec\n\n**Important** notes 🔥",
            "color": "navy",
            "emoji": "🚀",
            "emojis": ["🚀", "🔥"],
        },
    ).json()["card"]
    peer = c.post(f"/api/columns/{col1}/cards", json_body={"title": "Peer Card"}).json()["card"]

    png_bytes = make_png(3, 3, (36, 63, 99))
    att = c.upload_file(
        f"/api/cards/{rich['id']}/attachments", filename="cover.png", data=png_bytes
    ).json()["attachment"]
    assert c.patch(
        f"/api/cards/{rich['id']}", json_body={"cover_attachment_id": att["id"]}
    ).status == 200
    assert (
        c.post(
            f"/api/cards/{rich['id']}/links",
            json_body={"title": "Runbook", "url": "https://example.com/runbook"},
        ).status
        == 201
    )

    t1 = c.post(f"/api/cards/{rich['id']}/tasks", json_body={"title": "L1"}).json()["task"]
    t2 = c.post(
        f"/api/cards/{rich['id']}/tasks", json_body={"parent_id": t1["id"], "title": "L2"}
    ).json()["task"]
    t3 = c.post(
        f"/api/cards/{rich['id']}/tasks", json_body={"parent_id": t2["id"], "title": "L3"}
    ).json()["task"]
    assert (
        c.patch(
            f"/api/cards/{rich['id']}/tasks/{t3['id']}", json_body={"completed": True}
        ).status
        == 200
    )

    rel_out = c.post(
        f"/api/cards/{rich['id']}/relations",
        json_body={"target_card_id": peer["id"], "type": "blocks"},
    ).json()["relation"]
    rel_in = c.post(
        f"/api/cards/{peer['id']}/relations",
        json_body={"target_card_id": rich["id"], "type": "relates_to"},
    ).json()["relation"]

    # Move rich card to col2
    r_move = c.post(
        f"/api/cards/{rich['id']}/move",
        json_body={"target_column_id": col2, "position": 0},
    )
    assert r_move.status == 200
    assert r_move.json()["card"]["column_id"] == col2

    # Verify 100% preservation
    detail = c.get(f"/api/cards/{rich['id']}").json()
    assert detail["card"]["column_id"] == col2
    assert detail["card"]["color"] == "navy"
    assert detail["card"]["emoji"] == "🚀"
    assert detail["card"]["emojis"] == ["🚀", "🔥"]
    assert detail["card"]["cover_attachment_id"] == att["id"]
    assert len(detail["card"]["links"]) == 1
    assert len(detail["attachments"]) == 1
    assert c.get(f"/api/attachments/{att['id']}").body == png_bytes
    assert len(flatten_tasks(detail["tasks"])) == 3
    assert detail["task_summary"] == {"total": 3, "completed": 1, "percent": 33}

    rel_ids = {r["id"] for r in detail["relations"]}
    assert {rel_out["id"], rel_in["id"]}.issubset(rel_ids)
    peer_rel_ids = {r["id"] for r in c.get(f"/api/cards/{peer['id']}/relations").json()["relations"]}
    assert {rel_out["id"], rel_in["id"]}.issubset(peer_rel_ids)


# ---------------------------------------------------------------------------
# 2. Combined Multi-Criteria AND Filters + Live Task Mutation Updates
# ---------------------------------------------------------------------------


def test_combined_multi_criteria_and_filters_with_live_task_updates(
    standard_server: ServerProcess,
) -> None:
    c, board, col1, col2 = _setup_board_two_cols(standard_server)
    bid = board["id"]

    # Target card matching ALL criteria
    target = c.post(
        f"/api/columns/{col1}/cards",
        json_body={
            "title": "Apex Release Candidate",
            "description": "Includes release-anchor marker",
            "color": "navy",
            "emoji": "🚀",
            "emojis": ["🚀", "🔥"],
        },
    ).json()["card"]
    assert c.upload_file(f"/api/cards/{target['id']}/attachments", filename="t.png", data=make_png()).status == 201
    assert c.post(f"/api/cards/{target['id']}/links", json_body={"title": "PR", "url": "https://example.com/pr"}).status == 201
    t_root = c.post(f"/api/cards/{target['id']}/tasks", json_body={"title": "Verify build"}).json()["task"]
    assert c.post(f"/api/cards/{target['id']}/tasks", json_body={"parent_id": t_root["id"], "title": "Smoke test"}).status == 201

    # Companion card related to target
    blocker_tgt = c.post(
        f"/api/columns/{col2}/cards",
        json_body={"title": "Apex Downstream", "color": "sage", "emoji": "🚀", "emojis": ["🚀"]},
    ).json()["card"]
    assert (
        c.post(
            f"/api/cards/{target['id']}/relations",
            json_body={"target_card_id": blocker_tgt["id"], "type": "blocks"},
        ).status
        == 201
    )

    # Distractor cards missing one criterion each
    for idx, (col, color, emoji, add_img, add_link) in enumerate(
        [
            (col1, "navy", "🚀", False, True),   # missing image
            (col1, "navy", "🚀", True, False),   # missing link
            (col1, "amber", "🚀", True, True),   # wrong color
            (col1, "navy", "✅", True, True),    # wrong emoji
        ]
    ):
        d = c.post(
            f"/api/columns/{col}/cards",
            json_body={
                "title": f"Apex Distractor {idx}",
                "description": "release-anchor",
                "color": color,
                "emoji": emoji,
                "emojis": [emoji],
            },
        ).json()["card"]
        if add_img:
            c.upload_file(f"/api/cards/{d['id']}/attachments", filename=f"d{idx}.png", data=make_png())
        if add_link:
            c.post(f"/api/cards/{d['id']}/links", json_body={"title": "L", "url": "https://example.com"})
        c.post(f"/api/cards/{d['id']}/tasks", json_body={"title": "Pending"})

    combined_params = {
        "q": "release-anchor",
        "color": "navy,sage",
        "has_images": "true",
        "has_links": "true",
        "task_status": "pending",
        "has_relations": "true",
        "relation_type": "blocks",
        "related_to": blocker_tgt["id"],
        "emoji": "🚀",
    }

    r1 = c.get(f"/api/boards/{bid}/cards", params=combined_params)
    assert r1.status == 200
    assert [x["id"] for x in r1.json()["cards"]] == [target["id"]]

    r_snap = c.get(f"/api/boards/{bid}", params=combined_params)
    assert r_snap.status == 200
    assert r_snap.json()["filtered_cards"] == 1
    assert [x["id"] for x in r_snap.json()["cards"]] == [target["id"]]

    # Live task toggle with cascade_children=true -> moves card from pending to completed
    r_done = c.patch(
        f"/api/cards/{target['id']}/tasks/{t_root['id']}",
        json_body={"completed": True, "cascade_children": True},
    )
    assert r_done.status == 200
    assert r_done.json()["task_summary"] == {"total": 2, "completed": 2, "percent": 100}

    assert c.get(f"/api/boards/{bid}/cards", params=combined_params).json()["cards"] == []
    completed_params = dict(combined_params, task_status="completed")
    assert [
        x["id"] for x in c.get(f"/api/boards/{bid}/cards", params=completed_params).json()["cards"]
    ] == [target["id"]]


# ---------------------------------------------------------------------------
# 3. Atomic Cascade Deletes: Card, Column, Board + Relation Pruning + Disk Unlink
# ---------------------------------------------------------------------------


def test_atomic_cascade_deletes_prune_relations_and_unlink_disk_files(
    standard_server: ServerProcess,
) -> None:
    c, board, col1, col2 = _setup_board_two_cols(standard_server)
    data_dir = standard_server.resolved_data_dir

    # --- A. Card Cascade Delete ---
    cA = c.post(f"/api/columns/{col1}/cards", json_body={"title": "Chain A"}).json()["card"]
    cB = c.post(f"/api/columns/{col1}/cards", json_body={"title": "Chain B"}).json()["card"]
    cC = c.post(f"/api/columns/{col2}/cards", json_body={"title": "Chain C"}).json()["card"]

    attB = c.upload_file(
        f"/api/cards/{cB['id']}/attachments", filename="b.png", data=make_png()
    ).json()["attachment"]
    files_after_b = _count_upload_files(data_dir)
    assert len(files_after_b) == 1

    tB1 = c.post(f"/api/cards/{cB['id']}/tasks", json_body={"title": "B Root"}).json()["task"]
    assert c.post(f"/api/cards/{cB['id']}/tasks", json_body={"parent_id": tB1["id"], "title": "B Child"}).status == 201
    assert c.post(f"/api/cards/{cA['id']}/relations", json_body={"target_card_id": cB["id"], "type": "blocks"}).status == 201
    assert c.post(f"/api/cards/{cB['id']}/relations", json_body={"target_card_id": cC["id"], "type": "blocks"}).status == 201

    assert c.delete(f"/api/cards/{cB['id']}").status == 200
    assert_error_envelope(c.get(f"/api/attachments/{attB['id']}"), 404, "NOT_FOUND")
    assert c.get(f"/api/cards/{cA['id']}/relations").json()["relations"] == []
    assert c.get(f"/api/cards/{cC['id']}/relations").json()["relations"] == []
    assert _count_upload_files(data_dir) == set(), "Card delete must unlink upload file from disk"

    # --- B. Column Cascade Delete ---
    attA = c.upload_file(
        f"/api/cards/{cA['id']}/attachments", filename="a.jpg", data=make_jpeg()
    ).json()["attachment"]
    assert c.post(f"/api/cards/{cA['id']}/relations", json_body={"target_card_id": cC["id"], "type": "depends_on"}).status == 201
    assert len(_count_upload_files(data_dir)) == 1

    assert c.delete(f"/api/columns/{col1}").status == 200
    assert_error_envelope(c.get(f"/api/cards/{cA['id']}"), 404, "NOT_FOUND")
    assert_error_envelope(c.get(f"/api/attachments/{attA['id']}"), 404, "NOT_FOUND")
    assert c.get(f"/api/cards/{cC['id']}/relations").json()["relations"] == []
    assert _count_upload_files(data_dir) == set(), "Column delete must unlink upload files from disk"

    # --- C. Board Cascade Delete ---
    attC = c.upload_file(
        f"/api/cards/{cC['id']}/attachments", filename="c.png", data=make_png()
    ).json()["attachment"]
    assert len(_count_upload_files(data_dir)) == 1

    assert c.delete(f"/api/boards/{board['id']}").status == 200
    assert_error_envelope(c.get(f"/api/boards/{board['id']}"), 404, "NOT_FOUND")
    assert_error_envelope(c.get(f"/api/cards/{cC['id']}"), 404, "NOT_FOUND")
    assert_error_envelope(c.get(f"/api/attachments/{attC['id']}"), 404, "NOT_FOUND")
    assert _count_upload_files(data_dir) == set(), "Board delete must unlink all board upload files"


# ---------------------------------------------------------------------------
# 4. Concurrent Multi-User Parallel API Operations & Logout Isolation
# ---------------------------------------------------------------------------


def test_concurrent_multi_user_api_operations_and_logout_isolation(
    standard_server: ServerProcess,
) -> None:
    def _worker(idx: int) -> dict[str, Any]:
        c = standard_server.client(auth_mode="bearer")
        email = unique_email(f"conc{idx}")
        r_reg = c.register(email, "password123")
        assert r_reg.status == 201, f"Worker {idx} register failed: {r_reg.status} {r_reg.text}"

        b = c.post(
            "/api/boards", json_body={"title": f"Board {idx}", "default_columns": True}
        ).json()
        col1 = b["columns"][0]["id"]
        col2 = b["columns"][-1]["id"]

        created_cards = []
        for k in range(4):
            rc = c.post(f"/api/columns/{col1}/cards", json_body={"title": f"W{idx}-C{k}"})
            assert rc.status == 201
            card = rc.json()["card"]
            created_cards.append(card["id"])
            rt = c.post(f"/api/cards/{card['id']}/tasks", json_body={"title": f"T{k}"})
            assert rt.status == 201
            tid = rt.json()["task"]["id"]
            assert c.patch(f"/api/cards/{card['id']}/tasks/{tid}", json_body={"completed": True}).status == 200

        # Move half the cards to col2
        for cid in created_cards[:2]:
            rm = c.post(
                f"/api/cards/{cid}/move", json_body={"target_column_id": col2, "position": 0}
            )
            assert rm.status == 200

        snap = c.get(f"/api/boards/{b['board']['id']}").json()
        assert snap["total_cards"] == 4
        for col in snap["columns"]:
            col_cards = sorted(
                [x for x in snap["cards"] if x["column_id"] == col["id"]],
                key=lambda x: x["position"],
            )
            assert [x["position"] for x in col_cards] == list(range(len(col_cards)))
        return {"client": c, "board_id": b["board"]["id"]}

    with ThreadPoolExecutor(max_workers=8) as pool:
        results = list(pool.map(_worker, range(6)))

    # Logging out User 0 must not affect User 1's active session (F-03)
    assert results[0]["client"].logout().status == 200
    assert_error_envelope(
        results[0]["client"].get(f"/api/boards/{results[0]['board_id']}"),
        401,
        {"UNAUTHORIZED", "SESSION_EXPIRED"},
    )
    assert results[1]["client"].get(f"/api/boards/{results[1]['board_id']}").status == 200


# ---------------------------------------------------------------------------
# 5. Independent Cookie + Bearer Sessions for Same User
# ---------------------------------------------------------------------------


def test_cookie_and_bearer_concurrent_sessions_isolation(
    standard_server: ServerProcess,
) -> None:
    email = unique_email("dual")
    s1 = standard_server.client(auth_mode="cookie")
    assert s1.register(email, "password123").status == 201

    s2 = standard_server.client(auth_mode="bearer")
    assert s2.login(email, "password123").status == 200

    assert s1.post("/api/auth/extend").status == 200
    assert s2.get("/api/auth/me").status == 200

    # Logout Session 1 (cookie) -> Session 2 (Bearer) stays valid
    assert s1.logout().status == 200
    assert s2.get("/api/boards").status == 200


# ---------------------------------------------------------------------------
# 6. Session Extend Mid-Edit Preserves Unsaved Card State (Headless Chrome)
# ---------------------------------------------------------------------------


def test_session_extend_during_active_editing_in_chrome(
    fast_idle_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    api = fast_idle_server.client(auth_mode="cookie")
    email = unique_email("midedit")
    assert api.register(email, "password123").status == 201
    b = api.post(
        "/api/boards", json_body={"title": "MidEdit Board", "default_columns": True}
    ).json()
    card_title = unique_title("MidEditCard")
    card = api.post(
        f"/api/columns/{b['columns'][0]['id']}/cards", json_body={"title": card_title}
    ).json()["card"]

    page, guard = guarded_page
    guard.set_base_url(fast_idle_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(fast_idle_server.base_url, wait_until="networkidle")
    ui.login_ui(email, "password123")

    modal = ui.open_card_detail(card_title)
    edit_tab = ui.markdown_edit_tab(modal)
    if edit_tab.count() > 0 and edit_tab.is_visible():
        edit_tab.click()
    draft_text = "Unsaved draft preserved across session extend!"
    textarea = ui.markdown_textarea(modal)
    expect(textarea).to_be_visible(timeout=5000)
    textarea.fill(draft_text)

    # Stay idle until warning dialog appears over the open card modal
    warn_dlg = ui.session_warning_dialog()
    expect(warn_dlg).to_be_visible(timeout=8000)

    with page.expect_response(
        lambda r: "/api/auth/extend" in r.url and r.request.method == "POST",
        timeout=5000,
    ) as ext_resp:
        ui.session_extend_button(warn_dlg).click()
    assert ext_resp.value.status == 200
    expect(warn_dlg).to_be_hidden(timeout=3000)

    # Draft text in modal is still preserved and session remains authenticated
    assert draft_text in textarea.input_value()
    me_status = page.evaluate(
        "async () => (await fetch('/api/auth/me', {credentials:'same-origin'})).status"
    )
    assert me_status == 200


# ---------------------------------------------------------------------------
# 7. Markdown Referencing Uploaded Attachment + External Links + Emojis in Chrome
# ---------------------------------------------------------------------------


def test_markdown_referencing_uploaded_attachment_links_and_emojis_in_chrome(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    api = standard_server.client(auth_mode="cookie")
    email = unique_email("mdimg")
    assert api.register(email, "password123").status == 201
    b = api.post(
        "/api/boards", json_body={"title": "MD Media Board", "default_columns": True}
    ).json()
    card_title = unique_title("MDMediaCard")
    card = api.post(
        f"/api/columns/{b['columns'][0]['id']}/cards", json_body={"title": card_title}
    ).json()["card"]

    png = make_png(6, 6, (47, 80, 122))
    att = api.upload_file(
        f"/api/cards/{card['id']}/attachments", filename="diagram.png", data=png
    ).json()["attachment"]

    md_desc = (
        f"# Architecture 🚀\n\n"
        f"![Diagram](/api/attachments/{att['id']})\n\n"
        f"See [External Spec](https://example.com/spec) and ✅ checklist."
    )
    assert (
        api.patch(
            f"/api/cards/{card['id']}",
            json_body={"description": md_desc, "emoji": "🚀", "emojis": ["🚀", "✅"]},
        ).status
        == 200
    )
    assert (
        api.post(
            f"/api/cards/{card['id']}/links",
            json_body={"title": "Repo Link", "url": "https://example.org/repo"},
        ).status
        == 201
    )

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui(email, "password123")

    modal = ui.open_card_detail(card_title)
    preview_tab = ui.markdown_preview_tab(modal)
    if preview_tab.count() > 0 and preview_tab.is_visible():
        preview_tab.click()

    expect(modal.get_by_role("link", name="External Spec")).to_be_visible(timeout=5000)
    expect(modal.get_by_role("link", name="Repo Link")).to_be_visible(timeout=5000)
    expect(modal.get_by_text(re.compile(r"Architecture"))).to_be_visible(timeout=5000)

    # Confirm the attachment image rendered and loaded with naturalWidth > 0
    page.wait_for_function(
        f"""() => {{
          const imgs = Array.from(document.querySelectorAll('img[src*="/api/attachments/{att["id"]}"]'));
          return imgs.some(i => i.complete && i.naturalWidth > 0);
        }}""",
        timeout=5000,
    )

    audit = ui.audit_xss_dom()
    assert len(audit["externalAnchors"]) >= 2
    for a in audit["externalAnchors"]:
        assert a["target"] == "_blank"
        assert "noopener" in a["rel"]
