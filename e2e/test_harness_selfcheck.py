"""Offline self-checks for the E2E test harness (no Go server required)."""

from __future__ import annotations

import http.server
import json
import struct
import threading
import zlib
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from typing import Any, Iterator

import pytest

from helpers import (
    APIClient,
    APIResponse,
    METHOD_DEF_RE,
    NATIVE_DIALOG_CALL_RE,
    PageGuard,
    ServerProcess,
    UIHelpers,
    assert_error_envelope,
    assert_security_headers,
    assert_session_payload,
    encode_multipart,
    find_free_port,
    flatten_tasks,
    make_corrupt_png,
    make_gif,
    make_html_payload,
    make_jpeg,
    make_oversized_png,
    make_png,
    make_svg_payload,
    make_webp,
    make_webp_lossless,
    parse_mmss_seconds,
    strip_js_comments,
    strip_js_comments_and_strings,
)

pytestmark = pytest.mark.harness


# ---------------------------------------------------------------------------
# Ephemeral Local HTTP Server Helper (Only for Harness Self-Checks)
# ---------------------------------------------------------------------------


@contextmanager
def _ephemeral_http_server(
    handler_cls: type[http.server.BaseHTTPRequestHandler],
) -> Iterator[str]:
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler_cls)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        yield f"http://127.0.0.1:{port}"
    finally:
        server.shutdown()
        server.server_close()
        thread.join(timeout=3.0)


# ---------------------------------------------------------------------------
# 1. Binary Image & Malicious Payload Generator Self-Checks
# ---------------------------------------------------------------------------


def test_image_and_malicious_payload_generators() -> None:
    # PNG (1x1 + CRC verification + oversized > 5 MiB)
    png = make_png(3, 5, (36, 63, 99))
    assert png.startswith(b"\x89PNG\r\n\x1a\n")
    ihdr_len = struct.unpack(">I", png[8:12])[0]
    assert png[12:16] == b"IHDR"
    w, h = struct.unpack(">II", png[16:24])
    assert (w, h) == (3, 5)
    ihdr_crc_stored = struct.unpack(">I", png[16 + ihdr_len : 20 + ihdr_len])[0]
    ihdr_crc_calc = zlib.crc32(png[12 : 16 + ihdr_len]) & 0xFFFFFFFF
    assert ihdr_crc_stored == ihdr_crc_calc

    oversized = make_oversized_png()
    assert oversized.startswith(b"\x89PNG\r\n\x1a\n")
    assert len(oversized) > 5 * 1024 * 1024

    # JPEG
    jpg = make_jpeg()
    assert jpg.startswith(b"\xFF\xD8\xFF\xE0")
    assert b"JFIF\x00" in jpg[:20]
    assert jpg.endswith(b"\xFF\xD9")

    # GIF
    gif = make_gif()
    assert gif.startswith(b"GIF89a")
    assert gif.endswith(b"\x3B")

    # WebP (VP8 lossy & VP8L lossless)
    webp = make_webp()
    assert webp[:4] == b"RIFF" and webp[8:12] == b"WEBP" and webp[12:16] == b"VP8 "
    riff_size = struct.unpack("<I", webp[4:8])[0]
    assert riff_size == len(webp) - 8

    webp_l = make_webp_lossless()
    assert webp_l[:4] == b"RIFF" and webp_l[8:12] == b"WEBP" and webp_l[12:16] == b"VP8L"
    assert struct.unpack("<I", webp_l[4:8])[0] == len(webp_l) - 8

    # Malicious / spoofed payloads
    svg = make_svg_payload()
    assert b"<svg" in svg and b"<script>" in svg
    html = make_html_payload()
    assert b"<!DOCTYPE html>" in html and b"window.__xss" in html
    corrupt = make_corrupt_png()
    assert corrupt.startswith(b"\x89PNG\r\n\x1a\n") and b"IHDR" not in corrupt


# ---------------------------------------------------------------------------
# 2. APIClient Auth Modes, Multipart Encoding & Contract Assertions
# ---------------------------------------------------------------------------


def test_api_client_modes_cookies_and_multipart() -> None:
    class EchoHandler(http.server.BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
            pass

        def _respond(self) -> None:
            length = int(self.headers.get("Content-Length", "0") or "0")
            body = self.rfile.read(length) if length > 0 else b""
            payload = {
                "method": self.command,
                "path": self.path,
                "headers": {k.lower(): v for k, v in self.headers.items()},
                "body_len": len(body),
                "body_preview": body[:300].decode("latin1"),
            }
            raw = json.dumps(payload).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            if self.path == "/set-cookie":
                self.send_header(
                    "Set-Cookie",
                    "trello_session=abcdef123456; Path=/; HttpOnly; SameSite=Lax",
                )
            elif self.path == "/clear-cookie":
                self.send_header(
                    "Set-Cookie",
                    "trello_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax",
                )
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        do_GET = _respond
        do_POST = _respond
        do_DELETE = _respond

    with _ephemeral_http_server(EchoHandler) as base_url:
        # cookie mode: stores cookie, sends Cookie + X-Requested-With, clears on Max-Age=0
        c = APIClient(base_url, auth_mode="cookie")
        r1 = c.post("/set-cookie", json_body={"a": 1})
        assert r1.status == 200
        assert c.cookies.get("trello_session") == "abcdef123456"

        r2 = c.post("/echo", json_body={"hello": "world"})
        d2 = r2.json()
        assert d2["headers"]["cookie"] == "trello_session=abcdef123456"
        assert d2["headers"]["x-requested-with"] == "XMLHttpRequest"

        # cookie_no_csrf clone: sends Cookie, omits X-Requested-With
        c_nocsrf = c.clone(auth_mode="cookie_no_csrf")
        d3 = c_nocsrf.post("/echo", json_body={}).json()
        assert d3["headers"]["cookie"] == "trello_session=abcdef123456"
        assert "x-requested-with" not in d3["headers"]

        # bearer mode: sends Authorization: Bearer, omits Cookie & X-Requested-With
        c_bearer = APIClient(base_url, auth_mode="bearer", token="tok_999")
        d4 = c_bearer.post("/echo", json_body={}).json()
        assert d4["headers"]["authorization"] == "Bearer tok_999"
        assert "cookie" not in d4["headers"]
        assert "x-requested-with" not in d4["headers"]

        # none mode: sends no auth/cookie/csrf
        c_none = APIClient(base_url, auth_mode="none")
        d5 = c_none.get("/echo", params={"q": "abc", "flag": True}).json()
        assert "authorization" not in d5["headers"]
        assert "cookie" not in d5["headers"]
        assert "x-requested-with" not in d5["headers"]
        assert "q=abc" in d5["path"] and "flag=true" in d5["path"]

        # Multipart upload preserves traversal filename & custom Content-Type
        png = make_png()
        r_up = c.upload_file(
            "/upload",
            filename="../../etc/passwd.png",
            data=png,
            content_type="image/png",
        )
        up_preview = r_up.json()["body_preview"]
        assert 'filename="../../etc/passwd.png"' in up_preview
        assert "Content-Type: image/png" in up_preview

        # Clear cookie on Max-Age=0
        c.post("/clear-cookie")
        assert "trello_session" not in c.cookies


def test_contract_assertions_and_utilities() -> None:
    # Error envelope
    err_resp = APIResponse(
        status=422,
        headers={"content-type": "application/json; charset=utf-8"},
        raw_headers=[("Content-Type", "application/json; charset=utf-8")],
        body=json.dumps(
            {
                "error": {
                    "code": "VALIDATION_ERROR",
                    "message": "Invalid title",
                    "details": {"title": "required"},
                    "request_id": "req_12345",
                }
            }
        ).encode("utf-8"),
    )
    parsed_err = assert_error_envelope(err_resp, 422, "VALIDATION_ERROR")
    assert parsed_err["request_id"] == "req_12345"

    # Global vs attachment security headers
    global_hdrs = {
        "x-content-type-options": "nosniff",
        "x-frame-options": "DENY",
        "referrer-policy": "no-referrer",
        "content-security-policy": (
            "default-src 'self'; script-src 'self'; style-src 'self'; "
            "img-src 'self' blob: data:; object-src 'none'; base-uri 'none'; "
            "frame-ancestors 'none'"
        ),
    }
    assert_security_headers(
        APIResponse(200, global_hdrs, list(global_hdrs.items()), b"{}"),
        is_attachment=False,
    )

    att_hdrs = dict(global_hdrs, **{"content-security-policy": "default-src 'none'"})
    assert_security_headers(
        APIResponse(200, att_hdrs, list(att_hdrs.items()), make_png()),
        is_attachment=True,
    )

    # Session payload arithmetic
    now = datetime.now(timezone.utc).replace(microsecond=0)
    session = {
        "server_now": now.isoformat().replace("+00:00", "Z"),
        "last_activity_at": now.isoformat().replace("+00:00", "Z"),
        "warn_at": (now + timedelta(seconds=300)).isoformat().replace("+00:00", "Z"),
        "expires_at": (now + timedelta(seconds=360)).isoformat().replace("+00:00", "Z"),
        "idle_warning_seconds": 300,
        "idle_grace_seconds": 60,
        "remaining_seconds": 360,
    }
    assert_session_payload(session, expected_warning=300, expected_grace=60)

    # flatten_tasks handles both nested and flat task lists
    nested = [
        {"id": "t1", "title": "Root", "children": [{"id": "t2", "title": "Child", "children": [{"id": "t3", "title": "Grand"}]}]}
    ]
    flat = [
        {"id": "t1", "parent_id": "", "title": "Root"},
        {"id": "t2", "parent_id": "t1", "title": "Child"},
    ]
    assert [t["id"] for t in flatten_tasks(nested)] == ["t1", "t2", "t3"]
    assert [t["id"] for t in flatten_tasks(flat)] == ["t1", "t2"]

    # MM:SS parser & multipart helper
    assert parse_mmss_seconds("La sesión cerrará en 00:58 segundos") == 58
    body, ctype = encode_multipart(filename="a.png", data=b"xyz", content_type="image/png")
    assert ctype.startswith("multipart/form-data; boundary=")
    assert b"xyz" in body

    # Static JS comment/dialog regex accuracy
    sample_js = """
    // never call window.alert('hi')
    export class DialogManager {
      confirm(opts) { return opts; }
    }
    dialogManager.confirm({ title: "Delete" });
    """
    stripped = strip_js_comments_and_strings(sample_js)
    hits = [
        line
        for line in stripped.splitlines()
        if NATIVE_DIALOG_CALL_RE.search(line) and not METHOD_DEF_RE.search(line)
    ]
    assert hits == []
    assert NATIVE_DIALOG_CALL_RE.search(strip_js_comments_and_strings("window.alert('boom');"))
    assert "import" in strip_js_comments("/* comment */ import x from './a.js';")


# ---------------------------------------------------------------------------
# 3. ServerProcess CLI Flag Formatting & Free Port
# ---------------------------------------------------------------------------


def test_server_process_cli_flag_formatting_and_free_port() -> None:
    port = find_free_port()
    assert 1024 <= port <= 65535

    srv = ServerProcess(
        binary_path="/tmp/fake-trello-server",
        data_dir="/tmp/fake-data",
        port=port,
        idle_warning=3,
        idle_grace=3,
        max_upload_bytes=1024,
        pbkdf2_iterations=1000,
        cookie_secure=True,
        seed_demo=False,
        login_rate_limit=5,
    )
    args = srv.build_cli_args()
    assert args[0] == "/tmp/fake-trello-server"
    assert f"-addr=127.0.0.1:{port}" in args
    assert "-data-dir=/tmp/fake-data" in args
    assert "-idle-warning=3" in args
    assert "-idle-grace=3" in args
    assert "-max-upload-bytes=1024" in args
    assert "-pbkdf2-iterations=1000" in args
    assert "-cookie-secure=true" in args
    assert "-seed-demo=false" in args
    assert "-login-rate-limit=5" in args


# ---------------------------------------------------------------------------
# 4. Live Headless Google Chrome + PageGuard + UIHelpers Audits
# ---------------------------------------------------------------------------


def test_headless_chrome_page_guard_and_ui_audits(guarded_page: tuple[Any, PageGuard]) -> None:
    page, guard = guarded_page
    guard.check_on_teardown = False  # We explicitly test negative detection inside this test

    sample_html = """<!doctype html>
<html lang="es">
<head>
  <meta charset="utf-8" />
  <title>Harness UI Probe</title>
  <link rel="stylesheet" href="/style.css" />
</head>
<body>
  <header>
    <span>Trello Rústico</span>
    <select aria-label="Tablero"><option>Demo</option></select>
    <button type="button">+ Tablero</button>
    <button type="button">Filtros</button>
    <span>examine@example.com</span>
    <button type="button">Salir</button>
  </header>
  <main>
    <section data-column-id="c1">
      <article data-card-id="k1">
        <h3>Card Safe</h3>
        <a href="https://example.com/docs" target="_blank" rel="noopener noreferrer">Docs</a>
      </article>
      <input type="text" placeholder="Nueva tarjeta" />
    </section>
  </main>
  <script type="module" src="/app.js"></script>
</body>
</html>"""

    sample_css = """
body { margin: 0; background: #F7F8FA; color: #162A45; font-family: sans-serif; }
header { display: flex; align-items: center; gap: 12px; height: 56px; padding: 0 16px;
         background: #FFFFFF; border-bottom: 1px solid #D5DCE6; }
header button { background: #243F63; color: #FFFFFF; border: 1px solid #162A45; padding: 6px 10px; }
section { margin: 16px; padding: 12px; background: #FFFFFF; border: 1px solid #D5DCE6; width: 320px; }
article { padding: 10px; margin-bottom: 8px; background: #FFFFFF; border: 1px solid #D5DCE6; }
input { padding: 6px; border: 1px solid #D5DCE6; }
"""
    sample_js = "window.__harnessLoaded = true;"

    class UIProbeHandler(http.server.BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: Any) -> None:  # noqa: A002
            pass

        def do_GET(self) -> None:
            if self.path == "/":
                body, ctype, status = sample_html.encode(), "text/html; charset=utf-8", 200
            elif self.path == "/style.css":
                body, ctype, status = sample_css.encode(), "text/css; charset=utf-8", 200
            elif self.path == "/app.js":
                body, ctype, status = sample_js.encode(), "text/javascript; charset=utf-8", 200
            elif self.path == "/api/unauth":
                body, ctype, status = b'{"error":{"code":"UNAUTHORIZED"}}', "application/json", 401
            else:
                body, ctype, status = b"not found", "text/plain", 404
            self.send_response(status)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    with _ephemeral_http_server(UIProbeHandler) as base_url:
        guard.set_base_url(base_url)
        page.goto(base_url, wait_until="networkidle")

        assert page.evaluate("() => window.__harnessLoaded") is True
        ui = UIHelpers(page)

        # Positive visual & security DOM audits
        ui.audit_header_only_nav(expected_email="examine@example.com")
        ui.audit_border_line_system()
        ui.audit_sober_navy_palette()
        xss = ui.audit_xss_dom()
        assert len(xss["externalAnchors"]) == 1
        assert xss["externalAnchors"][0]["target"] == "_blank"
        assert "noopener" in xss["externalAnchors"][0]["rel"]
        ui.audit_zero_external_cdn_tags()
        guard.assert_clean()

        # Verify allow_http_error_statuses suppresses expected 401 Chromium resource log
        with guard.allow_http_error_statuses({401}):
            st = page.evaluate("async () => (await fetch('/api/unauth')).status")
            assert st == 401
        guard.assert_clean()

        # Verify PageGuard catches native browser alert() and fails assert_clean()
        page.evaluate("() => window.alert('forbidden native alert')")
        assert len(guard.native_dialogs) == 1
        assert guard.native_dialogs[0]["type"] == "alert"
        with pytest.raises(AssertionError, match="Forbidden native dialog"):
            guard.assert_clean()
