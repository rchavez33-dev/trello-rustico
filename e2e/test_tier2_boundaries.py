"""Tier 2 — Boundary, Validation, Error Envelope, and Security Hardening Tests.

Exercises every security invariant, input limit, graph cycle/depth guard,
passive vs hard-expired session behavior, IDOR matrix, upload validation,
and real headless Chrome stored XSS neutralization.
"""

from __future__ import annotations

import time
from pathlib import Path
from typing import Any

import pytest

from helpers import (
    DIRECTED_CYCLE_RELATION_TYPES,
    PageGuard,
    ServerProcess,
    UIHelpers,
    XSS_MARKDOWN,
    XSS_TITLE,
    assert_error_envelope,
    extract_set_cookie,
    make_corrupt_png,
    make_html_payload,
    make_oversized_png,
    make_png,
    make_svg_payload,
    parse_rfc3339,
    unique_email,
)

pytestmark = pytest.mark.tier2


def _setup_user_board(server: ServerProcess) -> tuple[Any, dict, list[dict]]:
    c = server.client(auth_mode="cookie")
    assert c.register(unique_email("t2"), "password123").status == 201
    b = c.post(
        "/api/boards", json_body={"title": "Boundary Board", "default_columns": True}
    ).json()
    return c, b["board"], b["columns"]


# ---------------------------------------------------------------------------
# 1. Auth & Registration Boundaries + Anti-Enumeration + Revocation
# ---------------------------------------------------------------------------


def test_auth_registration_and_login_boundaries(standard_server: ServerProcess) -> None:
    c = standard_server.client(auth_mode="none")

    # Invalid emails including bare demo alias "examine" rejected on register (F-01, F-04)
    for bad_email in ("examine", "no-at-sign", "user@localhost", "", "   "):
        r = c.register(bad_email, "password123")
        assert_error_envelope(r, 422, "VALIDATION_ERROR")

    # Short password (< 6) rejected; exact length 6 accepted
    email = unique_email("pwbound")
    assert_error_envelope(c.register(email, "12345"), 422, "VALIDATION_ERROR")
    r_ok = c.register(email, "123456")
    assert r_ok.status == 201

    # Case-insensitive duplicate email returns 409 EMAIL_ALREADY_EXISTS
    r_dup = c.register(email.upper(), "123456")
    assert_error_envelope(r_dup, 409, "EMAIL_ALREADY_EXISTS")

    # Anti-enumeration: wrong password vs unknown email yield identical 401 code & message
    r_wrong_pw = c.login(email, "wrongpass")
    e_wrong_pw = assert_error_envelope(r_wrong_pw, 401, "INVALID_CREDENTIALS")

    r_unknown = c.login(unique_email("nobody"), "wrongpass")
    e_unknown = assert_error_envelope(r_unknown, 401, "INVALID_CREDENTIALS")
    assert e_wrong_pw["code"] == e_unknown["code"]
    assert e_wrong_pw["message"] == e_unknown["message"]

    # Revoked session reuse rejected for BOTH cookie and Bearer token (F-03)
    sess_client = standard_server.client(auth_mode="cookie")
    r_in = sess_client.login(email, "123456")
    assert r_in.status == 200
    saved_cookie = dict(sess_client.cookies)
    saved_token = r_in.json()["token"]

    assert sess_client.logout().status == 200

    stale_cookie_client = standard_server.client(auth_mode="cookie")
    stale_cookie_client.cookies = saved_cookie
    assert_error_envelope(
        stale_cookie_client.get("/api/boards"), 401, {"UNAUTHORIZED", "SESSION_EXPIRED"}
    )

    stale_bearer_client = standard_server.client(auth_mode="bearer")
    stale_bearer_client.token = saved_token
    assert_error_envelope(
        stale_bearer_client.get("/api/boards"), 401, {"UNAUTHORIZED", "SESSION_EXPIRED"}
    )


# ---------------------------------------------------------------------------
# 2. Unauthenticated Access Matrix (F-05)
# ---------------------------------------------------------------------------


def test_unauthenticated_access_rejected_across_all_protected_endpoints(
    standard_server: ServerProcess,
) -> None:
    anon = standard_server.client(auth_mode="none")
    endpoints = [
        ("GET", "/api/auth/me"),
        ("GET", "/api/auth/session"),
        ("POST", "/api/auth/extend"),
        ("POST", "/api/auth/logout"),
        ("GET", "/api/boards"),
        ("POST", "/api/boards"),
        ("GET", "/api/boards/missing"),
        ("PATCH", "/api/columns/missing"),
        ("GET", "/api/cards/missing"),
        ("GET", "/api/attachments/missing"),
        ("GET", "/api/cards/missing/tasks"),
        ("GET", "/api/cards/missing/relations"),
    ]
    for method, path in endpoints:
        r = anon.request(method, path, json_body={} if method in ("POST", "PATCH") else None)
        assert_error_envelope(r, 401, "UNAUTHORIZED")


# ---------------------------------------------------------------------------
# 3. CSRF Enforcement & Bearer Isolation (F-02, F-38)
# ---------------------------------------------------------------------------


def test_csrf_protection_and_transport_isolation(standard_server: ServerProcess) -> None:
    cookie_c = standard_server.client(auth_mode="cookie")
    r_reg = cookie_c.register(unique_email("csrf"), "password123")
    assert r_reg.status == 201
    token = r_reg.json()["token"]

    b_id = cookie_c.post("/api/boards", json_body={"title": "CSRF Board"}).json()["board"]["id"]

    # Cookie without CSRF header -> 403 FORBIDDEN on mutating methods
    no_csrf = cookie_c.clone(auth_mode="cookie_no_csrf")
    assert no_csrf.get("/api/boards").status == 200  # safe GET exempt
    assert_error_envelope(
        no_csrf.post("/api/boards", json_body={"title": "Blocked"}), 403, "FORBIDDEN"
    )
    assert_error_envelope(
        no_csrf.patch(f"/api/boards/{b_id}", json_body={"title": "Blocked"}), 403, "FORBIDDEN"
    )
    assert_error_envelope(no_csrf.delete(f"/api/boards/{b_id}"), 403, "FORBIDDEN")
    assert_error_envelope(no_csrf.post("/api/auth/extend"), 403, "FORBIDDEN")
    assert_error_envelope(no_csrf.post("/api/auth/logout"), 403, "FORBIDDEN")

    # Alternate accepted header X-Trello-Client: web succeeds
    alt_csrf = cookie_c.clone(auth_mode="cookie", csrf_header=("X-Trello-Client", "web"))
    assert alt_csrf.post("/api/boards", json_body={"title": "Alt CSRF OK"}).status == 201

    # Bearer-only mutation succeeds WITHOUT X-Requested-With and WITHOUT cookies
    bearer_c = standard_server.client(auth_mode="bearer")
    bearer_c.token = token
    assert bearer_c.post("/api/boards", json_body={"title": "Bearer OK"}).status == 201


# ---------------------------------------------------------------------------
# 4. Login Rate Limiting (F-02, F-38)
# ---------------------------------------------------------------------------


def test_login_rate_limiting(rate_limit_server: ServerProcess) -> None:
    c = rate_limit_server.client(auth_mode="none")
    statuses: list[int] = []
    hit_429 = False
    for i in range(10):
        r = c.login("examine", f"wrong-password-{i}")
        statuses.append(r.status)
        if r.status == 429:
            assert_error_envelope(r, 429, "RATE_LIMITED")
            hit_429 = True
            break
        assert_error_envelope(r, 401, "INVALID_CREDENTIALS")
    assert hit_429, f"Expected 429 RATE_LIMITED with -login-rate-limit=5, got: {statuses}"
    assert statuses.count(401) <= 5, f"Allowed too many attempts before 429: {statuses}"


# ---------------------------------------------------------------------------
# 5. Session Passive Peek & Hard Backend Expiration + Secure Cookie Flag
# ---------------------------------------------------------------------------


def test_session_passive_peek_and_hard_expiry(fast_idle_server: ServerProcess) -> None:
    c = fast_idle_server.client(auth_mode="cookie")
    r_in = c.login("examine", "password")
    assert r_in.status == 200
    token = r_in.json()["token"]
    initial_last = parse_rfc3339(r_in.json()["session"]["last_activity_at"])

    # Passive polling during idle must NOT extend last_activity_at
    time.sleep(1.2)
    r_s1 = c.get("/api/auth/session")
    assert r_s1.status == 200
    assert parse_rfc3339(r_s1.json()["session"]["last_activity_at"]) == initial_last

    r_p1 = c.get("/api/auth/me", params={"peek": "1"})
    assert r_p1.status == 200
    assert parse_rfc3339(r_p1.json()["session"]["last_activity_at"]) == initial_last

    # Continue passive peeking past idle_warning (3s) + idle_grace (3s) = 6s
    deadline = time.monotonic() + 7.5
    expired_resp = None
    while time.monotonic() < deadline:
        time.sleep(0.5)
        r_poll = c.get("/api/auth/session")
        if r_poll.status == 401:
            expired_resp = r_poll
            break
        assert r_poll.status == 200
        assert parse_rfc3339(r_poll.json()["session"]["last_activity_at"]) == initial_last

    assert expired_resp is not None, "Session failed to expire after idle_warning + idle_grace"
    assert_error_envelope(expired_resp, 401, "SESSION_EXPIRED")
    sc = extract_set_cookie(expired_resp, "trello_session")
    assert sc is not None and ("max-age=0" in sc.lower() or "trello_session=;" in sc.lower())

    # Bearer token for same expired session also rejected
    bearer = fast_idle_server.client(auth_mode="bearer")
    bearer.token = token
    assert_error_envelope(
        bearer.get("/api/boards"), 401, {"SESSION_EXPIRED", "UNAUTHORIZED"}
    )


def test_cookie_secure_flag(cookie_secure_server: ServerProcess) -> None:
    c = cookie_secure_server.client(auth_mode="cookie")
    r = c.login("examine", "password")
    assert r.status == 200
    sc = extract_set_cookie(r, "trello_session")
    assert sc is not None and "secure" in sc.lower(), (
        f"Expected Secure attribute on Set-Cookie when -cookie-secure=true, got: {sc!r}"
    )


# ---------------------------------------------------------------------------
# 6. Cross-User IDOR Isolation Matrix (404 NOT_FOUND on Every Resource)
# ---------------------------------------------------------------------------


def test_cross_user_idor_matrix_returns_404(standard_server: ServerProcess) -> None:
    cA, bA, colsA = _setup_user_board(standard_server)
    colA = colsA[0]["id"]
    cardA1 = cA.post(f"/api/columns/{colA}/cards", json_body={"title": "Secret A1"}).json()["card"]
    cardA2 = cA.post(f"/api/columns/{colA}/cards", json_body={"title": "Secret A2"}).json()["card"]
    linkA = cA.post(
        f"/api/cards/{cardA1['id']}/links",
        json_body={"title": "Private", "url": "https://private.example.com"},
    ).json()["link"]
    attA = cA.upload_file(
        f"/api/cards/{cardA1['id']}/attachments", filename="secret.png", data=make_png()
    ).json()["attachment"]
    taskA = cA.post(
        f"/api/cards/{cardA1['id']}/tasks", json_body={"title": "Private Task"}
    ).json()["task"]
    relA = cA.post(
        f"/api/cards/{cardA1['id']}/relations",
        json_body={"target_card_id": cardA2["id"], "type": "blocks"},
    ).json()["relation"]

    cB, _, colsB = _setup_user_board(standard_server)
    colB = colsB[0]["id"]
    cardB = cB.post(f"/api/columns/{colB}/cards", json_body={"title": "Card B"}).json()["card"]

    idor_calls = [
        # Board
        ("GET", f"/api/boards/{bA['id']}", None),
        ("PATCH", f"/api/boards/{bA['id']}", {"title": "Hijacked"}),
        ("DELETE", f"/api/boards/{bA['id']}", None),
        ("GET", f"/api/boards/{bA['id']}/cards", None),
        # Column
        ("POST", f"/api/boards/{bA['id']}/columns", {"title": "Injected"}),
        ("PATCH", f"/api/columns/{colA}", {"title": "Hijacked"}),
        ("POST", f"/api/columns/{colA}/move", {"position": 0}),
        ("DELETE", f"/api/columns/{colA}", None),
        # Card
        ("POST", f"/api/columns/{colA}/cards", {"title": "Injected"}),
        ("GET", f"/api/cards/{cardA1['id']}", None),
        ("PATCH", f"/api/cards/{cardA1['id']}", {"title": "Hijacked"}),
        ("POST", f"/api/cards/{cardA1['id']}/move", {"target_column_id": colB, "position": 0}),
        ("POST", f"/api/cards/{cardB['id']}/move", {"target_column_id": colA, "position": 0}),
        ("DELETE", f"/api/cards/{cardA1['id']}", None),
        # Links
        ("POST", f"/api/cards/{cardA1['id']}/links", {"title": "X", "url": "https://x.test"}),
        ("DELETE", f"/api/cards/{cardA1['id']}/links/{linkA['id']}", None),
        # Attachments
        ("GET", f"/api/attachments/{attA['id']}", None),
        ("DELETE", f"/api/cards/{cardA1['id']}/attachments/{attA['id']}", None),
        # Tasks
        ("GET", f"/api/cards/{cardA1['id']}/tasks", None),
        ("POST", f"/api/cards/{cardA1['id']}/tasks", {"title": "Injected"}),
        ("PATCH", f"/api/cards/{cardA1['id']}/tasks/{taskA['id']}", {"completed": True}),
        ("POST", f"/api/cards/{cardA1['id']}/tasks/{taskA['id']}/move", {"position": 0}),
        ("DELETE", f"/api/cards/{cardA1['id']}/tasks/{taskA['id']}", None),
        # Relations (including cross-user relation from B's card to A's card)
        ("GET", f"/api/cards/{cardA1['id']}/relations", None),
        ("POST", f"/api/cards/{cardA1['id']}/relations", {"target_card_id": cardA2["id"], "type": "relates_to"}),
        ("POST", f"/api/cards/{cardB['id']}/relations", {"target_card_id": cardA1["id"], "type": "blocks"}),
        ("DELETE", f"/api/cards/{cardA1['id']}/relations/{relA['id']}", None),
    ]

    for method, path, body in idor_calls:
        r = cB.request(method, path, json_body=body)
        assert_error_envelope(r, 404, "NOT_FOUND")

    # Upload to User A's card -> 404 NOT_FOUND
    r_up = cB.upload_file(
        f"/api/cards/{cardA1['id']}/attachments", filename="evil.png", data=make_png()
    )
    assert_error_envelope(r_up, 404, "NOT_FOUND")

    # Verify User A's resources remain completely untouched
    assert cA.get(f"/api/cards/{cardA1['id']}").json()["card"]["title"] == "Secret A1"
    assert cA.get(f"/api/attachments/{attA['id']}").status == 200


# ---------------------------------------------------------------------------
# 7. Image Upload Security, Path Traversal & Size Caps (F-13, F-14)
# ---------------------------------------------------------------------------


def test_image_upload_security_spoofing_traversal_and_5mib_cap(
    standard_server: ServerProcess,
) -> None:
    c, _, cols = _setup_user_board(standard_server)
    card_id = c.post(
        f"/api/columns/{cols[0]['id']}/cards", json_body={"title": "Upload Sec"}
    ).json()["card"]["id"]

    # SVG spoofed as PNG -> 415 UNSUPPORTED_IMAGE_TYPE
    r_svg = c.upload_file(
        f"/api/cards/{card_id}/attachments",
        filename="evil.png",
        data=make_svg_payload(),
        content_type="image/png",
    )
    assert_error_envelope(r_svg, 415, "UNSUPPORTED_IMAGE_TYPE")

    # HTML spoofed as JPEG -> 415 UNSUPPORTED_IMAGE_TYPE
    r_html = c.upload_file(
        f"/api/cards/{card_id}/attachments",
        filename="evil.jpg",
        data=make_html_payload(),
        content_type="image/jpeg",
    )
    assert_error_envelope(r_html, 415, "UNSUPPORTED_IMAGE_TYPE")

    # Corrupt PNG magic bytes -> 415 UNSUPPORTED_IMAGE_TYPE
    r_corrupt = c.upload_file(
        f"/api/cards/{card_id}/attachments",
        filename="corrupt.png",
        data=make_corrupt_png(),
        content_type="image/png",
    )
    assert_error_envelope(r_corrupt, 415, "UNSUPPORTED_IMAGE_TYPE")

    # Path traversal filename -> sanitized flat storage inside <data-dir>/uploads/ (or 422)
    r_trav = c.upload_file(
        f"/api/cards/{card_id}/attachments",
        filename="../../etc/passwd.png",
        data=make_png(),
        content_type="image/png",
    )
    assert r_trav.status in (201, 422), f"Unexpected status on traversal upload: {r_trav.status}"
    uploads_dir = standard_server.resolved_data_dir / "uploads"
    if r_trav.status == 201:
        att = r_trav.json()["attachment"]
        assert ".." not in att.get("filename", "") and "/" not in att.get("filename", "")
        assert uploads_dir.is_dir()
        files = list(uploads_dir.rglob("*"))
        assert len(files) >= 1
        for f in files:
            assert uploads_dir.resolve() in f.resolve().parents

    # Oversized > 5 MiB valid PNG -> 413 PAYLOAD_TOO_LARGE
    r_big = c.upload_file(
        f"/api/cards/{card_id}/attachments",
        filename="huge.png",
        data=make_oversized_png(),
        content_type="image/png",
    )
    assert_error_envelope(r_big, 413, "PAYLOAD_TOO_LARGE")


def test_small_upload_cap_boundary(small_upload_server: ServerProcess) -> None:
    c, _, cols = _setup_user_board(small_upload_server)
    card_id = c.post(
        f"/api/columns/{cols[0]['id']}/cards", json_body={"title": "Small Cap"}
    ).json()["card"]["id"]

    # 69-byte PNG succeeds under 1024-byte cap
    assert (
        c.upload_file(
            f"/api/cards/{card_id}/attachments", filename="tiny.png", data=make_png()
        ).status
        == 201
    )

    # > 1024-byte PNG rejected with 413 PAYLOAD_TOO_LARGE
    r_over = c.upload_file(
        f"/api/cards/{card_id}/attachments",
        filename="over.png",
        data=make_png(pad_bytes=1200),
    )
    assert_error_envelope(r_over, 413, "PAYLOAD_TOO_LARGE")


# ---------------------------------------------------------------------------
# 8. Input Validation, URLs, Colors, Emojis, JSON Size Limits (F-09..F-18, F-29)
# ---------------------------------------------------------------------------


def test_input_validation_urls_colors_emojis_and_json_limits(
    standard_server: ServerProcess,
) -> None:
    c, board, cols = _setup_user_board(standard_server)
    bid = board["id"]
    col_id = cols[0]["id"]

    # Malformed JSON -> 400
    r_bad_json = c.request_raw(
        "POST",
        "/api/boards",
        raw_body=b'{"title": bad_json',
        content_type="application/json",
    )
    assert_error_envelope(r_bad_json, 400, {"INVALID_JSON", "BAD_REQUEST"})

    # Oversized JSON (> 1 MiB) -> 413 PAYLOAD_TOO_LARGE
    huge_payload = ('{"title":"X","description":"' + ("a" * (1048576 + 4096)) + '"}').encode("utf-8")
    r_huge_json = c.request_raw(
        "POST",
        f"/api/columns/{col_id}/cards",
        raw_body=huge_payload,
        content_type="application/json",
    )
    assert_error_envelope(r_huge_json, 413, "PAYLOAD_TOO_LARGE")

    # Unknown API route -> 404 NOT_FOUND JSON envelope (never HTML)
    assert_error_envelope(c.get("/api/does/not/exist"), 404, "NOT_FOUND")

    # Empty / whitespace / >200 titles rejected; 200-char title accepted
    for bad_title in ("", "   ", "A" * 201):
        assert_error_envelope(
            c.post("/api/boards", json_body={"title": bad_title}), 422, "VALIDATION_ERROR"
        )
        assert_error_envelope(
            c.post(f"/api/boards/{bid}/columns", json_body={"title": bad_title}),
            422,
            "VALIDATION_ERROR",
        )
        assert_error_envelope(
            c.post(f"/api/columns/{col_id}/cards", json_body={"title": bad_title}),
            422,
            "VALIDATION_ERROR",
        )

    assert (
        c.post(f"/api/columns/{col_id}/cards", json_body={"title": "B" * 200}).status
        == 201
    )

    # Description 50000 accepted vs 50001 rejected
    assert (
        c.post(
            f"/api/columns/{col_id}/cards",
            json_body={"title": "MaxDesc", "description": "d" * 50000},
        ).status
        == 201
    )
    assert_error_envelope(
        c.post(
            f"/api/columns/{col_id}/cards",
            json_body={"title": "OverDesc", "description": "d" * 50001},
        ),
        422,
        "VALIDATION_ERROR",
    )

    card_id = c.post(
        f"/api/columns/{col_id}/cards", json_body={"title": "Validation Target"}
    ).json()["card"]["id"]

    # Task title boundaries
    assert_error_envelope(
        c.post(f"/api/cards/{card_id}/tasks", json_body={"title": "   "}),
        422,
        "VALIDATION_ERROR",
    )
    assert_error_envelope(
        c.post(f"/api/cards/{card_id}/tasks", json_body={"title": "T" * 201}),
        422,
        "VALIDATION_ERROR",
    )

    # Invalid card color & CSS injection rejected
    for bad_color in ("neon-pink", "red; background:url(javascript:alert(1))", "#162A45"):
        assert_error_envelope(
            c.patch(f"/api/cards/{card_id}", json_body={"color": bad_color}),
            422,
            "VALIDATION_ERROR",
        )

    # Card emojis limit: 10 accepted, 11 rejected
    ten_emojis = ["🚀", "🔥", "✅", "⚡", "📌", "🎯", "💡", "🛠️", "🔒", "⭐"]
    assert c.patch(f"/api/cards/{card_id}", json_body={"emojis": ten_emojis}).status == 200
    assert_error_envelope(
        c.patch(f"/api/cards/{card_id}", json_body={"emojis": ten_emojis + ["🎉"]}),
        422,
        "VALIDATION_ERROR",
    )

    # Structured links dangerous schemes & > 2048 chars rejected
    bad_urls = [
        "javascript:alert(1)",
        "JAVASCRIPT:window.__xss=1",
        "data:text/html,<script>alert(1)</script>",
        "vbscript:msgbox(1)",
        "file:///etc/passwd",
        "https://example.com/" + ("a" * 2040),
    ]
    for bad_url in bad_urls:
        assert_error_envelope(
            c.post(f"/api/cards/{card_id}/links", json_body={"title": "Bad", "url": bad_url}),
            422,
            {"INVALID_URL", "VALIDATION_ERROR"},
        )

    # Card move to nonexistent column (404) and cross-board column (rejected, never 200)
    assert_error_envelope(
        c.post(
            f"/api/cards/{card_id}/move",
            json_body={"target_column_id": "col_nonexistent", "position": 0},
        ),
        404,
        "NOT_FOUND",
    )
    other_board = c.post(
        "/api/boards", json_body={"title": "Other Board", "default_columns": True}
    ).json()
    other_col_id = other_board["columns"][0]["id"]
    r_xboard = c.post(
        f"/api/cards/{card_id}/move",
        json_body={"target_column_id": other_col_id, "position": 0},
    )
    assert r_xboard.status in (400, 404, 422), (
        f"Cross-board card move should be rejected, got {r_xboard.status}"
    )
    assert_error_envelope(r_xboard, r_xboard.status)


# ---------------------------------------------------------------------------
# 9. Task Tree Depth-10 Limit & Cycle Guards (F-19)
# ---------------------------------------------------------------------------


def test_task_tree_depth_10_limit_and_cycle_guards(
    standard_server: ServerProcess,
) -> None:
    c, _, cols = _setup_user_board(standard_server)
    card_id = c.post(
        f"/api/columns/{cols[0]['id']}/cards", json_body={"title": "Deep Tasks"}
    ).json()["card"]["id"]

    # Build chain of exact depth 1..10
    chain: list[dict] = []
    parent_id: str | None = None
    for depth in range(1, 11):
        payload: dict[str, Any] = {"title": f"Depth {depth}"}
        if parent_id is not None:
            payload["parent_id"] = parent_id
        r = c.post(f"/api/cards/{card_id}/tasks", json_body=payload)
        assert r.status == 201, f"Depth {depth} task should succeed, got {r.status} {r.text}"
        node = r.json()["task"]
        chain.append(node)
        parent_id = node["id"]

    # Depth 11 rejected with 422 TASK_CYCLE
    r_d11 = c.post(
        f"/api/cards/{card_id}/tasks",
        json_body={"parent_id": chain[-1]["id"], "title": "Depth 11 Illegal"},
    )
    assert_error_envelope(r_d11, 422, {"TASK_CYCLE", "VALIDATION_ERROR"})

    # Reparent onto self -> 422 TASK_CYCLE
    r_self = c.post(
        f"/api/cards/{card_id}/tasks/{chain[0]['id']}/move",
        json_body={"new_parent_id": chain[0]["id"], "position": 0},
    )
    assert_error_envelope(r_self, 422, "TASK_CYCLE")

    # Reparent ancestor (depth 1) under descendant (depth 4) -> 422 TASK_CYCLE
    r_desc = c.post(
        f"/api/cards/{card_id}/tasks/{chain[0]['id']}/move",
        json_body={"new_parent_id": chain[3]["id"], "position": 0},
    )
    assert_error_envelope(r_desc, 422, "TASK_CYCLE")

    # Reparent 3-level subtree under depth-9 node (would push deepest leaf to depth 12) -> 422
    s1 = c.post(f"/api/cards/{card_id}/tasks", json_body={"title": "Sub1"}).json()["task"]
    s2 = c.post(
        f"/api/cards/{card_id}/tasks", json_body={"parent_id": s1["id"], "title": "Sub2"}
    ).json()["task"]
    assert (
        c.post(
            f"/api/cards/{card_id}/tasks", json_body={"parent_id": s2["id"], "title": "Sub3"}
        ).status
        == 201
    )
    r_over_depth = c.post(
        f"/api/cards/{card_id}/tasks/{s1['id']}/move",
        json_body={"new_parent_id": chain[8]["id"], "position": 0},
    )
    assert_error_envelope(r_over_depth, 422, {"TASK_CYCLE", "VALIDATION_ERROR"})


# ---------------------------------------------------------------------------
# 10. Relation Graph Self, Duplicate & 3-Node Directed Cycle Guards (F-22, F-23)
# ---------------------------------------------------------------------------


def test_relation_graph_self_duplicate_and_3node_cycle_guards(
    standard_server: ServerProcess,
) -> None:
    c, _, cols = _setup_user_board(standard_server)
    col_id = cols[0]["id"]

    cards = [
        c.post(f"/api/columns/{col_id}/cards", json_body={"title": f"Node {name}"}).json()["card"]
        for name in ("A", "B", "C")
    ]
    cA, cB, cC = cards[0]["id"], cards[1]["id"], cards[2]["id"]

    # Invalid relation type -> 422
    assert_error_envelope(
        c.post(
            f"/api/cards/{cA}/relations",
            json_body={"target_card_id": cB, "type": "invalid_rel_type"},
        ),
        422,
        "VALIDATION_ERROR",
    )

    # Self-relation -> 422
    assert_error_envelope(
        c.post(
            f"/api/cards/{cA}/relations",
            json_body={"target_card_id": cA, "type": "blocks"},
        ),
        422,
        {"VALIDATION_ERROR", "RELATION_CYCLE"},
    )

    # Duplicate relation -> 409 DUPLICATE_RELATION
    r_first = c.post(
        f"/api/cards/{cA}/relations",
        json_body={"target_card_id": cB, "type": "relates_to"},
    )
    assert r_first.status == 201
    assert_error_envelope(
        c.post(
            f"/api/cards/{cA}/relations",
            json_body={"target_card_id": cB, "type": "relates_to"},
        ),
        409,
        "DUPLICATE_RELATION",
    )

    # 2-node & 3-node directed cycles for EVERY directed type (blocks, depends_on, parent_of)
    for rtype in DIRECTED_CYCLE_RELATION_TYPES:
        r1 = c.post(
            f"/api/cards/{cA}/relations", json_body={"target_card_id": cB, "type": rtype}
        )
        assert r1.status == 201, f"Failed {rtype} A->B: {r1.status} {r1.text}"

        # 2-node cycle B -> A rejected
        r_2cycle = c.post(
            f"/api/cards/{cB}/relations", json_body={"target_card_id": cA, "type": rtype}
        )
        assert_error_envelope(r_2cycle, 422, "RELATION_CYCLE")

        # Extend to A -> B -> C, then 3-node cycle C -> A rejected
        r2 = c.post(
            f"/api/cards/{cB}/relations", json_body={"target_card_id": cC, "type": rtype}
        )
        assert r2.status == 201
        r_3cycle = c.post(
            f"/api/cards/{cC}/relations", json_body={"target_card_id": cA, "type": rtype}
        )
        assert_error_envelope(r_3cycle, 422, "RELATION_CYCLE")


# ---------------------------------------------------------------------------
# 11. Filter Edge Cases (F-21)
# ---------------------------------------------------------------------------


def test_filter_empty_and_invalid_edge_cases(standard_server: ServerProcess) -> None:
    c, board, cols = _setup_user_board(standard_server)
    bid = board["id"]
    assert c.post(f"/api/columns/{cols[0]['id']}/cards", json_body={"title": "Only Card"}).status == 201

    r_empty = c.get(f"/api/boards/{bid}/cards", params={"q": "no-such-token-xyz"})
    assert r_empty.status == 200
    d = r_empty.json()
    assert d["cards"] == []
    assert d["filtered"] == 0
    assert d["total"] == 1

    # Invalid filter value must not cause 500
    r_invalid = c.get(f"/api/boards/{bid}/cards", params={"task_status": "bogus_status"})
    assert r_invalid.status in (200, 422)
    if r_invalid.status == 422:
        assert_error_envelope(r_invalid, 422)


# ---------------------------------------------------------------------------
# 12. Stored XSS Neutralization in Real Headless Chrome (F-15, F-16, F-38)
# ---------------------------------------------------------------------------


def test_stored_xss_neutralized_in_headless_chrome(
    standard_server: ServerProcess, guarded_page: tuple[Any, PageGuard]
) -> None:
    from playwright.sync_api import expect

    api = standard_server.client(auth_mode="cookie")
    email = unique_email("xss")
    assert api.register(email, "password123").status == 201
    board_data = api.post(
        "/api/boards", json_body={"title": "XSS Audit Board", "default_columns": True}
    ).json()
    col_id = board_data["columns"][0]["id"]

    card = api.post(
        f"/api/columns/{col_id}/cards",
        json_body={"title": XSS_TITLE, "description": XSS_MARKDOWN},
    ).json()["card"]
    assert (
        api.post(
            f"/api/cards/{card['id']}/tasks",
            json_body={"title": 'Task <script>window.__xss=77</script>'},
        ).status
        == 201
    )

    page, guard = guarded_page
    guard.set_base_url(standard_server.base_url)
    ui = UIHelpers(page)

    with guard.allow_http_error_statuses({401}):
        page.goto(standard_server.base_url, wait_until="networkidle")
    ui.login_ui(email, "password123")

    # Board view renders card title safely as text without executing inline onerror
    expect(page.get_by_text("Card", exact=False).first).to_be_visible(timeout=8000)
    assert page.evaluate("() => window.__xss === undefined") is True

    # Open card detail modal & switch to Markdown Preview tab
    modal = ui.open_card_detail("Card")
    preview_tab = ui.markdown_preview_tab(modal)
    if preview_tab.count() > 0 and preview_tab.is_visible():
        preview_tab.click()

    expect(modal.get_by_role("link", name="Safe Docs")).to_be_visible(timeout=5000)

    audit = ui.audit_xss_dom()
    assert len(audit["externalAnchors"]) >= 1
    for anchor in audit["externalAnchors"]:
        assert anchor["target"] == "_blank", f"External anchor missing target=_blank: {anchor}"
        assert "noopener" in anchor["rel"], f"External anchor missing rel=noopener: {anchor}"
