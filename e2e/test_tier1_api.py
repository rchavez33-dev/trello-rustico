"""Tier 1 (Layer 1 — HTTP/REST API) isolated happy-path feature coverage tests.

Covers all API-accessible features in F-01 through F-38 strictly against the
public CLI and REST contracts documented in PROJECT.md.
"""

from __future__ import annotations

import re
import time

import pytest

from helpers import (
    APIClient,
    CARD_COLORS,
    RELATION_INVERSES,
    RELATION_TYPES,
    ServerProcess,
    assert_error_envelope,
    assert_security_headers,
    assert_session_payload,
    extract_set_cookie,
    flatten_tasks,
    make_gif,
    make_jpeg,
    make_png,
    make_webp,
    parse_rfc3339,
    unique_email,
)

pytestmark = pytest.mark.tier1


def _register_and_board(
    server: ServerProcess, *, auth_mode: str = "cookie"
) -> tuple[APIClient, dict, list[dict]]:
    client = server.client(auth_mode=auth_mode)  # type: ignore[arg-type]
    email = unique_email("t1")
    r_reg = client.register(email, "password123", name="Tier1 User")
    assert r_reg.status == 201, f"Register failed: {r_reg.status} {r_reg.text}"
    r_board = client.post(
        "/api/boards",
        json_body={
            "title": "Tier1 Board",
            "description": "Isolated feature board",
            "default_columns": True,
        },
    )
    assert r_board.status == 201, f"Board create failed: {r_board.status} {r_board.text}"
    data = r_board.json()
    return client, data["board"], data["columns"]


# ---------------------------------------------------------------------------
# F-36, F-38: Health, Embedded SPA Static Serving & Security Headers
# ---------------------------------------------------------------------------


def test_health_and_embedded_static_assets(standard_server: ServerProcess) -> None:
    client = standard_server.client(auth_mode="none")

    r_health = client.get("/api/health")
    assert r_health.status == 200
    assert_security_headers(r_health)
    hdata = r_health.json()
    assert hdata.get("status") == "ok"
    parse_rfc3339(hdata["time"])

    r_index = client.get("/")
    assert r_index.status == 200
    assert "text/html" in r_index.header("content-type").lower()
    assert_security_headers(r_index)
    html = r_index.text

    # Zero external CDN script/link tags in embedded HTML (including protocol-relative //)
    external_tags = re.findall(
        r"""<(?:script|link)\b[^>]+(?:src|href)=["'](?:https?:)?//""", html, re.I
    )
    assert external_tags == [], f"External CDN tags found in HTML: {external_tags}"

    # Verify local .css and .js assets referenced by index.html serve 200 with strict MIME
    css_refs = re.findall(r"""href=["']([^"']+\.css(?:\?[^"']*)?)["']""", html, re.I)
    js_refs = re.findall(r"""src=["']([^"']+\.js(?:\?[^"']*)?)["']""", html, re.I)
    assert css_refs, "Expected at least one local .css stylesheet referenced in index.html"
    assert js_refs, "Expected at least one local .js module referenced in index.html"

    for href in css_refs:
        path = href if href.startswith("/") else f"/{href.lstrip('./')}"
        r_css = client.get(path)
        assert r_css.status == 200, f"CSS asset {path} returned {r_css.status}"
        assert "text/css" in r_css.header("content-type").lower()
        assert_security_headers(r_css)

    for src in js_refs:
        path = src if src.startswith("/") else f"/{src.lstrip('./')}"
        r_js = client.get(path)
        assert r_js.status == 200, f"JS asset {path} returned {r_js.status}"
        assert "javascript" in r_js.header("content-type").lower()
        assert_security_headers(r_js)


# ---------------------------------------------------------------------------
# F-01, F-02, F-03, F-05: Auth Lifecycle (Cookie + CSRF & Bearer-Only)
# ---------------------------------------------------------------------------


def test_auth_register_login_me_logout(standard_server: ServerProcess) -> None:
    email = unique_email("auth")
    password = "secretpassword"

    # 0. Unauthenticated /api/boards returns 401 UNAUTHORIZED (F-05)
    anon = standard_server.client(auth_mode="none")
    assert_error_envelope(anon.get("/api/boards"), 401, "UNAUTHORIZED")

    # 1. Register via Cookie client
    client = standard_server.client(auth_mode="cookie")
    r_reg = client.register(email, password, name="Alice")
    assert r_reg.status == 201
    assert_security_headers(r_reg)
    reg_data = r_reg.json()
    assert reg_data["user"]["email"].lower() == email.lower()
    assert isinstance(reg_data["token"], str) and len(reg_data["token"]) >= 32
    assert_session_payload(reg_data["session"], expected_warning=300, expected_grace=60)

    sc = extract_set_cookie(r_reg, "trello_session")
    assert sc is not None, f"Missing trello_session Set-Cookie: {r_reg.set_cookies}"
    sc_lower = sc.lower()
    assert "httponly" in sc_lower
    assert "samesite=lax" in sc_lower
    assert "path=/" in sc_lower
    assert "trello_session" in client.cookies

    # 2. /api/auth/me via Cookie
    r_me = client.get("/api/auth/me")
    assert r_me.status == 200
    assert r_me.json()["user"]["email"].lower() == email.lower()
    assert_session_payload(r_me.json()["session"], expected_warning=300, expected_grace=60)

    # 3. Logout via Cookie + CSRF clears cookie
    r_out = client.logout()
    assert r_out.status == 200
    assert r_out.json().get("status") == "logged_out"
    sc_out = extract_set_cookie(r_out, "trello_session")
    assert sc_out is not None and (
        "max-age=0" in sc_out.lower() or "trello_session=;" in sc_out.lower()
    )
    assert "trello_session" not in client.cookies

    # 4. Login + Bearer-only transport (no cookies, no CSRF header)
    bearer = standard_server.client(auth_mode="bearer")
    r_login = bearer.login(email, password)
    assert r_login.status == 200
    login_data = r_login.json()
    assert login_data["user"]["email"].lower() == email.lower()
    assert isinstance(login_data["token"], str) and len(login_data["token"]) >= 32
    assert_session_payload(login_data["session"], expected_warning=300, expected_grace=60)

    r_me_bearer = bearer.get("/api/auth/me")
    assert r_me_bearer.status == 200
    assert r_me_bearer.json()["user"]["email"].lower() == email.lower()

    r_out_bearer = bearer.logout()
    assert r_out_bearer.status == 200
    assert r_out_bearer.json().get("status") == "logged_out"


# ---------------------------------------------------------------------------
# F-04: Seeded Demo Account Aliases & Starter Board
# ---------------------------------------------------------------------------


def test_seeded_demo_account_aliases_and_starter_board(
    standard_server: ServerProcess,
) -> None:
    for alias in ("examine", "examine@example.com", "example@example.com", "  EXAMINE  "):
        c = standard_server.client(auth_mode="cookie")
        r = c.login(alias, "password")
        assert r.status == 200, f"Demo alias {alias!r} failed login: {r.status} {r.text}"
        assert r.json()["user"]["email"] == "examine@example.com"

        r_boards = c.get("/api/boards")
        assert r_boards.status == 200
        boards = r_boards.json()["boards"]
        assert len(boards) >= 1, "Seeded demo account must have >= 1 starter board"

        r_snap = c.get(f"/api/boards/{boards[0]['id']}")
        assert r_snap.status == 200
        snap = r_snap.json()
        assert len(snap["columns"]) >= 1
        assert snap["total_cards"] >= 1


# ---------------------------------------------------------------------------
# F-06, F-07: Passive Session Peek & Explicit Extend
# ---------------------------------------------------------------------------


def test_session_peek_and_extend(standard_server: ServerProcess) -> None:
    client = standard_server.client(auth_mode="cookie")
    r_login = client.login("examine", "password")
    assert r_login.status == 200
    initial_last_activity = parse_rfc3339(r_login.json()["session"]["last_activity_at"])

    time.sleep(1.1)

    r_sess = client.get("/api/auth/session")
    assert r_sess.status == 200
    assert_session_payload(r_sess.json()["session"], expected_warning=300, expected_grace=60)
    peek1 = parse_rfc3339(r_sess.json()["session"]["last_activity_at"])
    assert peek1 == initial_last_activity, "GET /api/auth/session must NOT update last_activity_at"

    r_peek = client.get("/api/auth/me", params={"peek": "1"})
    assert r_peek.status == 200
    peek2 = parse_rfc3339(r_peek.json()["session"]["last_activity_at"])
    assert peek2 == initial_last_activity, "GET /api/auth/me?peek=1 must NOT update last_activity_at"

    r_ext = client.post("/api/auth/extend")
    assert r_ext.status == 200
    ext_sess = r_ext.json()["session"]
    assert_session_payload(ext_sess, expected_warning=300, expected_grace=60)
    extended_at = parse_rfc3339(ext_sess["last_activity_at"])
    assert extended_at > initial_last_activity, (
        "POST /api/auth/extend must advance last_activity_at"
    )


# ---------------------------------------------------------------------------
# F-09, F-30: Board CRUD
# ---------------------------------------------------------------------------


def test_board_crud(standard_server: ServerProcess) -> None:
    client = standard_server.client(auth_mode="cookie")
    assert client.register(unique_email("board"), "password123").status == 201

    r_create = client.post(
        "/api/boards",
        json_body={
            "title": "Roadmap Q1",
            "description": "Core delivery plan",
            "default_columns": True,
        },
    )
    assert r_create.status == 201
    created = r_create.json()
    board = created["board"]
    assert board["title"] == "Roadmap Q1"
    assert board["description"] == "Core delivery plan"
    assert isinstance(created["columns"], list) and len(created["columns"]) >= 1
    bid = board["id"]

    r_list = client.get("/api/boards")
    assert r_list.status == 200
    assert any(b["id"] == bid for b in r_list.json()["boards"])

    r_get = client.get(f"/api/boards/{bid}")
    assert r_get.status == 200
    snap = r_get.json()
    for key in ("board", "columns", "cards", "relations", "total_cards", "filtered_cards"):
        assert key in snap, f"Board snapshot missing key {key!r}"
    assert snap["board"]["id"] == bid
    assert snap["total_cards"] == 0
    assert snap["filtered_cards"] == 0

    r_patch = client.patch(
        f"/api/boards/{bid}",
        json_body={"title": "Roadmap Q2", "description": "Updated plan"},
    )
    assert r_patch.status == 200
    assert r_patch.json()["board"]["title"] == "Roadmap Q2"
    assert r_patch.json()["board"]["description"] == "Updated plan"

    r_del = client.delete(f"/api/boards/{bid}")
    assert r_del.status == 200
    assert r_del.json().get("deleted") is True

    r_after = client.get(f"/api/boards/{bid}")
    assert_error_envelope(r_after, 404, "NOT_FOUND")


# ---------------------------------------------------------------------------
# F-10, F-30: Column CRUD & Reordering
# ---------------------------------------------------------------------------


def test_column_crud_and_reorder(standard_server: ServerProcess) -> None:
    client = standard_server.client(auth_mode="cookie")
    assert client.register(unique_email("col"), "password123").status == 201

    r_b = client.post(
        "/api/boards", json_body={"title": "Col Board", "default_columns": False}
    )
    assert r_b.status == 201
    bid = r_b.json()["board"]["id"]

    cols = []
    for title in ("Backlog", "In Progress", "Done"):
        r_c = client.post(f"/api/boards/{bid}/columns", json_body={"title": title})
        assert r_c.status == 201
        cols.append(r_c.json()["column"])

    # Rename middle column
    r_ren = client.patch(f"/api/columns/{cols[1]['id']}", json_body={"title": "Doing"})
    assert r_ren.status == 200
    assert r_ren.json()["column"]["title"] == "Doing"

    # Move last column ("Done") to position 0
    r_move = client.post(f"/api/columns/{cols[2]['id']}/move", json_body={"position": 0})
    assert r_move.status == 200
    moved = r_move.json()
    ordered = sorted(moved["columns"], key=lambda x: x["position"])
    assert [c["position"] for c in ordered] == list(range(len(ordered)))
    assert ordered[0]["id"] == cols[2]["id"]

    # Delete column
    r_del = client.delete(f"/api/columns/{cols[0]['id']}")
    assert r_del.status == 200
    assert r_del.json().get("deleted") is True

    r_snap = client.get(f"/api/boards/{bid}")
    assert r_snap.status == 200
    remaining_ids = [c["id"] for c in r_snap.json()["columns"]]
    assert cols[0]["id"] not in remaining_ids


# ---------------------------------------------------------------------------
# F-11, F-12, F-17, F-18: Card CRUD, All 8 Colors, UTF-8 Emojis & Move
# ---------------------------------------------------------------------------


def test_card_crud_colors_emojis_and_move(standard_server: ServerProcess) -> None:
    client, board, columns = _register_and_board(standard_server)
    bid = board["id"]
    if len(columns) < 2:
        r_extra = client.post(f"/api/boards/{bid}/columns", json_body={"title": "Second"})
        assert r_extra.status == 201
        columns.append(r_extra.json()["column"])
    col1, col2 = columns[0]["id"], columns[1]["id"]

    # Default color is "none" when omitted
    r_c1 = client.post(f"/api/columns/{col1}/cards", json_body={"title": "Alpha 🚀"})
    assert r_c1.status == 201
    c1 = r_c1.json()["card"]
    assert c1["title"] == "Alpha 🚀"
    assert c1["color"] == "none"

    r_c2 = client.post(
        f"/api/columns/{col1}/cards",
        json_body={
            "title": "Beta ✅",
            "description": "# Heading\n\n**Bold** and 🔥 emoji",
            "color": "navy",
            "emoji": "🔥",
            "emojis": ["🔥", "🚀", "✅"],
        },
    )
    assert r_c2.status == 201
    c2 = r_c2.json()["card"]
    assert c2["color"] == "navy"
    assert c2["emoji"] == "🔥"
    assert c2["emojis"] == ["🔥", "🚀", "✅"]

    # Verify all 8 allowlisted colors accepted
    for color in CARD_COLORS:
        r_col = client.patch(f"/api/cards/{c1['id']}", json_body={"color": color})
        assert r_col.status == 200, f"Color {color!r} rejected: {r_col.status} {r_col.text}"
        assert r_col.json()["card"]["color"] == color

    # GET full card detail
    r_detail = client.get(f"/api/cards/{c2['id']}")
    assert r_detail.status == 200
    detail = r_detail.json()
    for key in ("card", "attachments", "tasks", "task_summary", "relations"):
        assert key in detail
    assert detail["card"]["description"] == "# Heading\n\n**Bold** and 🔥 emoji"

    # Reorder within same column (move c2 to position 0)
    r_reord = client.post(
        f"/api/cards/{c2['id']}/move",
        json_body={"target_column_id": col1, "position": 0},
    )
    assert r_reord.status == 200
    snap1 = client.get(f"/api/boards/{bid}").json()
    col1_cards = sorted(
        [c for c in snap1["cards"] if c["column_id"] == col1],
        key=lambda x: x["position"],
    )
    assert [c["position"] for c in col1_cards] == [0, 1]
    assert col1_cards[0]["id"] == c2["id"]

    # Cross-column move (move c2 to col2 at position 0)
    r_cross = client.post(
        f"/api/cards/{c2['id']}/move",
        json_body={"target_column_id": col2, "position": 0},
    )
    assert r_cross.status == 200
    assert r_cross.json()["card"]["column_id"] == col2
    assert r_cross.json()["card"]["position"] == 0

    snap2 = client.get(f"/api/boards/{bid}").json()
    c1_remaining = [c for c in snap2["cards"] if c["column_id"] == col1]
    c2_in_col2 = [c for c in snap2["cards"] if c["column_id"] == col2]
    assert [c["position"] for c in c1_remaining] == [0]
    assert [c["id"] for c in c2_in_col2] == [c2["id"]]

    # Delete card
    r_del = client.delete(f"/api/cards/{c1['id']}")
    assert r_del.status == 200
    assert r_del.json().get("deleted") is True
    assert_error_envelope(client.get(f"/api/cards/{c1['id']}"), 404, "NOT_FOUND")


# ---------------------------------------------------------------------------
# F-16: Structured Hyperlinks CRUD
# ---------------------------------------------------------------------------


def test_structured_links_crud(standard_server: ServerProcess) -> None:
    client, _, columns = _register_and_board(standard_server)
    card_id = client.post(
        f"/api/columns/{columns[0]['id']}/cards", json_body={"title": "Links Card"}
    ).json()["card"]["id"]

    valid_links = [
        ("HTTPS Docs", "https://example.com/docs"),
        ("HTTP Spec", "http://example.org/spec"),
        ("Support Mail", "mailto:support@example.com"),
    ]
    created_ids = []
    for title, url in valid_links:
        r = client.post(
            f"/api/cards/{card_id}/links", json_body={"title": title, "url": url}
        )
        assert r.status == 201, f"Valid link {url!r} failed: {r.status} {r.text}"
        body = r.json()
        assert body["link"]["url"] == url
        assert body["link"]["title"] == title
        created_ids.append(body["link"]["id"])

    r_get = client.get(f"/api/cards/{card_id}")
    assert r_get.status == 200
    assert len(r_get.json()["card"]["links"]) == 3

    r_del = client.delete(f"/api/cards/{card_id}/links/{created_ids[0]}")
    assert r_del.status == 200
    assert r_del.json().get("deleted") is True
    assert len(r_del.json()["card"]["links"]) == 2


# ---------------------------------------------------------------------------
# F-13, F-14, F-38: Image Attachments (PNG, JPEG, GIF, WEBP), Serving & Cover
# ---------------------------------------------------------------------------


def test_image_attachments_all_4_formats_and_cover(
    standard_server: ServerProcess,
) -> None:
    client, _, columns = _register_and_board(standard_server)
    card_id = client.post(
        f"/api/columns/{columns[0]['id']}/cards", json_body={"title": "Media Card"}
    ).json()["card"]["id"]

    samples = [
        ("sample.png", "image/png", make_png(2, 2, (36, 63, 99))),
        ("sample.jpg", "image/jpeg", make_jpeg()),
        ("sample.gif", "image/gif", make_gif()),
        ("sample.webp", "image/webp", make_webp()),
    ]

    uploaded: list[tuple[str, str, bytes]] = []
    for fname, expected_mime, raw in samples:
        r_up = client.upload_file(
            f"/api/cards/{card_id}/attachments",
            filename=fname,
            data=raw,
            content_type=expected_mime,
        )
        assert r_up.status == 201, f"Upload {fname} failed: {r_up.status} {r_up.text}"
        att = r_up.json()["attachment"]
        uploaded.append((att["id"], expected_mime, raw))

        r_dl = client.get(f"/api/attachments/{att['id']}")
        assert r_dl.status == 200
        assert r_dl.body == raw, f"Downloaded bytes mismatch for {fname}"
        assert expected_mime in r_dl.header("content-type").lower()
        assert_security_headers(r_dl, is_attachment=True)

    # Set first attachment as card cover
    first_att_id = uploaded[0][0]
    r_cov = client.patch(
        f"/api/cards/{card_id}", json_body={"cover_attachment_id": first_att_id}
    )
    assert r_cov.status == 200
    assert r_cov.json()["card"]["cover_attachment_id"] == first_att_id

    # Delete attachment -> subsequent GET returns 404
    r_del = client.delete(f"/api/cards/{card_id}/attachments/{first_att_id}")
    assert r_del.status == 200
    assert r_del.json().get("deleted") is True
    assert_error_envelope(
        client.get(f"/api/attachments/{first_att_id}"), 404, "NOT_FOUND"
    )


# ---------------------------------------------------------------------------
# F-19, F-20: Hierarchical Task Trees, Reparenting, Cascade & Summary
# ---------------------------------------------------------------------------


def test_task_tree_crud_nesting_reparent_cascade_and_summary(
    standard_server: ServerProcess,
) -> None:
    client, _, columns = _register_and_board(standard_server)
    card_id = client.post(
        f"/api/columns/{columns[0]['id']}/cards", json_body={"title": "Task Tree Card"}
    ).json()["card"]["id"]

    # Empty task tree
    r_empty = client.get(f"/api/cards/{card_id}/tasks")
    assert r_empty.status == 200
    assert r_empty.json()["tasks"] == []
    assert r_empty.json()["task_summary"] == {"total": 0, "completed": 0, "percent": 0}

    # Build 2 roots + nested child + grandchild (4 tasks total)
    r1 = client.post(f"/api/cards/{card_id}/tasks", json_body={"title": "Root A"}).json()["task"]
    r2 = client.post(f"/api/cards/{card_id}/tasks", json_body={"title": "Root B"}).json()["task"]
    c1 = client.post(
        f"/api/cards/{card_id}/tasks",
        json_body={"parent_id": r1["id"], "title": "Child A1"},
    ).json()["task"]
    g1 = client.post(
        f"/api/cards/{card_id}/tasks",
        json_body={"parent_id": c1["id"], "title": "Grandchild A1a"},
    ).json()["task"]

    # Cascade-complete Root A -> 3 of 4 tasks completed (75%)
    r_patch = client.patch(
        f"/api/cards/{card_id}/tasks/{r1['id']}",
        json_body={"title": "Root A (Done)", "completed": True, "cascade_children": True},
    )
    assert r_patch.status == 200
    pdata = r_patch.json()
    assert pdata["task"]["title"] == "Root A (Done)"
    assert pdata["task_summary"] == {"total": 4, "completed": 3, "percent": 75}
    flat = {t["id"]: t for t in flatten_tasks(pdata["tasks"])}
    assert flat[r1["id"]]["completed"] is True
    assert flat[c1["id"]]["completed"] is True
    assert flat[g1["id"]]["completed"] is True
    assert flat[r2["id"]]["completed"] is False

    # Reparent Child A1 under Root B
    r_move = client.post(
        f"/api/cards/{card_id}/tasks/{c1['id']}/move",
        json_body={"new_parent_id": r2["id"], "position": 0},
    )
    assert r_move.status == 200
    assert r_move.json()["task"]["parent_id"] == r2["id"]

    # Delete Root B -> atomically deletes Root B + Child A1 + Grandchild A1a
    r_del = client.delete(f"/api/cards/{card_id}/tasks/{r2['id']}")
    assert r_del.status == 200
    ddata = r_del.json()
    assert {r2["id"], c1["id"], g1["id"]}.issubset(set(ddata["deleted_ids"]))
    assert ddata["task_summary"] == {"total": 1, "completed": 1, "percent": 100}


# ---------------------------------------------------------------------------
# F-22, F-23: Typed Card Relations & Bidirectional Inverse Projections
# ---------------------------------------------------------------------------


def test_card_relations_all_types_and_inverse_projections(
    standard_server: ServerProcess,
) -> None:
    client, _, columns = _register_and_board(standard_server)
    col_id = columns[0]["id"]

    src = client.post(f"/api/columns/{col_id}/cards", json_body={"title": "Source"}).json()["card"]
    targets = []
    for idx, rtype in enumerate(RELATION_TYPES):
        t = client.post(
            f"/api/columns/{col_id}/cards", json_body={"title": f"Target {idx} {rtype}"}
        ).json()["card"]
        targets.append((rtype, t))

    created_rels = []
    for rtype, tgt in targets:
        r = client.post(
            f"/api/cards/{src['id']}/relations",
            json_body={"target_card_id": tgt["id"], "type": rtype},
        )
        assert r.status == 201, f"Relation {rtype!r} failed: {r.status} {r.text}"
        rel = r.json()["relation"]
        created_rels.append((rtype, tgt["id"], rel["id"]))

    # Outgoing projections on src
    r_out = client.get(f"/api/cards/{src['id']}/relations")
    assert r_out.status == 200
    out_rels = r_out.json()["relations"]
    assert len(out_rels) == len(RELATION_TYPES)
    for rtype, tgt_id, rel_id in created_rels:
        match = [x for x in out_rels if x["id"] == rel_id]
        assert len(match) == 1
        assert match[0]["direction"] == "outgoing"
        assert match[0]["display_type"] == rtype
        assert match[0]["related_card"]["id"] == tgt_id

        # Incoming inverse projection on target
        r_in = client.get(f"/api/cards/{tgt_id}/relations")
        assert r_in.status == 200
        in_rels = r_in.json()["relations"]
        in_match = [x for x in in_rels if x["id"] == rel_id]
        assert len(in_match) == 1
        assert in_match[0]["direction"] == "incoming"
        assert in_match[0]["display_type"] == RELATION_INVERSES[rtype]
        assert in_match[0]["related_card"]["id"] == src["id"]

    # Delete one relation -> removed from both sides
    first_rtype, first_tgt_id, first_rel_id = created_rels[0]
    r_del = client.delete(f"/api/cards/{src['id']}/relations/{first_rel_id}")
    assert r_del.status == 200
    assert r_del.json().get("deleted") is True
    assert all(
        x["id"] != first_rel_id
        for x in client.get(f"/api/cards/{src['id']}/relations").json()["relations"]
    )
    assert all(
        x["id"] != first_rel_id
        for x in client.get(f"/api/cards/{first_tgt_id}/relations").json()["relations"]
    )


# ---------------------------------------------------------------------------
# F-21: Multi-Criteria Filtering (Every Filter Parameter Individually)
# ---------------------------------------------------------------------------


def test_filters_every_criterion_individually(standard_server: ServerProcess) -> None:
    client, board, columns = _register_and_board(standard_server)
    bid = board["id"]
    if len(columns) < 2:
        columns.append(
            client.post(f"/api/boards/{bid}/columns", json_body={"title": "Col 2"}).json()["column"]
        )
    col1, col2 = columns[0]["id"], columns[1]["id"]

    # Card A: navy, emoji 🚀, image, link, pending task, blocks Card B
    cA = client.post(
        f"/api/columns/{col1}/cards",
        json_body={
            "title": "Alpha Launch",
            "description": "Contains needle-alpha keyword",
            "color": "navy",
            "emoji": "🚀",
            "emojis": ["🚀"],
        },
    ).json()["card"]
    assert (
        client.upload_file(
            f"/api/cards/{cA['id']}/attachments", filename="a.png", data=make_png()
        ).status
        == 201
    )
    assert (
        client.post(
            f"/api/cards/{cA['id']}/links",
            json_body={"title": "Docs", "url": "https://example.com"},
        ).status
        == 201
    )
    assert (
        client.post(f"/api/cards/{cA['id']}/tasks", json_body={"title": "Todo 1"}).status
        == 201
    )

    # Card B: sage, col2, completed task, blocked_by Card A
    cB = client.post(
        f"/api/columns/{col2}/cards",
        json_body={"title": "Beta Polish", "color": "sage", "emoji": "✅", "emojis": ["✅"]},
    ).json()["card"]
    tB = client.post(f"/api/cards/{cB['id']}/tasks", json_body={"title": "Done 1"}).json()["task"]
    assert (
        client.patch(
            f"/api/cards/{cB['id']}/tasks/{tB['id']}", json_body={"completed": True}
        ).status
        == 200
    )

    # Card C: amber, col1, no images, no links, no tasks, no relations
    cC = client.post(
        f"/api/columns/{col1}/cards",
        json_body={"title": "Gamma Plain", "color": "amber"},
    ).json()["card"]

    assert (
        client.post(
            f"/api/cards/{cA['id']}/relations",
            json_body={"target_card_id": cB["id"], "type": "blocks"},
        ).status
        == 201
    )

    def _query_ids(**params) -> set[str]:
        r = client.get(f"/api/boards/{bid}/cards", params=params)
        assert r.status == 200, f"Filter {params} failed: {r.status} {r.text}"
        data = r.json()
        assert data["total"] == 3
        assert data["filtered"] == len(data["cards"])
        return {c["id"] for c in data["cards"]}

    assert _query_ids(q="needle-alpha") == {cA["id"]}
    assert _query_ids(color="navy") == {cA["id"]}
    assert _query_ids(color="navy,sage") == {cA["id"], cB["id"]}
    assert _query_ids(column_id=col2) == {cB["id"]}
    assert _query_ids(emoji="🚀") == {cA["id"]}
    assert _query_ids(has_images="true") == {cA["id"]}
    assert _query_ids(has_images="false") == {cB["id"], cC["id"]}
    assert _query_ids(has_links="true") == {cA["id"]}
    assert _query_ids(has_links="false") == {cB["id"], cC["id"]}
    assert _query_ids(has_tasks="true") == {cA["id"], cB["id"]}
    assert _query_ids(has_tasks="false") == {cC["id"]}
    assert _query_ids(task_status="pending") == {cA["id"]}
    assert _query_ids(task_status="completed") == {cB["id"]}
    assert _query_ids(task_status="has_tasks") == {cA["id"], cB["id"]}
    assert _query_ids(task_status="no_tasks") == {cC["id"]}
    assert _query_ids(has_relations="true") == {cA["id"], cB["id"]}
    assert _query_ids(has_relations="false") == {cC["id"]}
    assert _query_ids(relation_type="blocks") == {cA["id"], cB["id"]}
    assert _query_ids(related_to=cB["id"]) == {cA["id"]}

    # Also verify GET /api/boards/{id} supports filter params with total_cards/filtered_cards
    r_snap = client.get(f"/api/boards/{bid}", params={"color": "navy"})
    assert r_snap.status == 200
    snap = r_snap.json()
    assert snap["total_cards"] == 3
    assert snap["filtered_cards"] == 1
    assert [c["id"] for c in snap["cards"]] == [cA["id"]]


# ---------------------------------------------------------------------------
# F-36: CLI Flag -seed-demo=false
# ---------------------------------------------------------------------------


def test_cli_seed_demo_false_flag(no_seed_server: ServerProcess) -> None:
    client = no_seed_server.client(auth_mode="cookie")
    r = client.login("examine", "password")
    assert_error_envelope(r, 401, "INVALID_CREDENTIALS")
