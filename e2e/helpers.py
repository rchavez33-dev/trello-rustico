"""Opaque-box E2E test helpers for Trello Rústico.

All HTTP, binary image generation, multipart encoding, server process lifecycle,
and contract assertion utilities use Python 3.12 stdlib exclusively.
Playwright is imported lazily only when browser helpers are invoked.
"""

from __future__ import annotations

import base64
import colorsys
import http.client
import json
import os
import re
import shutil
import signal
import socket
import struct
import subprocess
import tempfile
import time
import urllib.parse
import uuid
import zlib
from contextlib import contextmanager
from dataclasses import dataclass, field
from datetime import datetime, timezone
from pathlib import Path
from typing import Any, Literal

# ---------------------------------------------------------------------------
# Public Domain Constants (from PROJECT.md §5)
# ---------------------------------------------------------------------------

CARD_COLORS: tuple[str, ...] = (
    "none",
    "navy",
    "steel",
    "slate",
    "sage",
    "amber",
    "burgundy",
    "plum",
)

RELATION_TYPES: tuple[str, ...] = (
    "relates_to",
    "blocks",
    "depends_on",
    "duplicates",
    "parent_of",
)

RELATION_INVERSES: dict[str, str] = {
    "blocks": "blocked_by",
    "depends_on": "required_by",
    "parent_of": "child_of",
    "duplicates": "duplicated_by",
    "relates_to": "relates_to",
}

DIRECTED_CYCLE_RELATION_TYPES: tuple[str, ...] = (
    "blocks",
    "depends_on",
    "parent_of",
)

REPO_ROOT: Path = Path(__file__).resolve().parent.parent

# ---------------------------------------------------------------------------
# Pure-Python Minimal Binary Image & Malicious Payload Generators
# ---------------------------------------------------------------------------


def _png_chunk(chunk_type: bytes, data: bytes) -> bytes:
    body = chunk_type + data
    crc = zlib.crc32(body) & 0xFFFFFFFF
    return struct.pack(">I", len(data)) + body + struct.pack(">I", crc)


def make_png(
    width: int = 1,
    height: int = 1,
    rgb: tuple[int, int, int] = (36, 63, 99),
    pad_bytes: int = 0,
) -> bytes:
    """Generate a valid RGB PNG image (decoded by Go image/png and browsers)."""
    assert width >= 1 and height >= 1
    r, g, b = rgb
    ihdr_data = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    row = b"\x00" + bytes([r, g, b]) * width
    raw_scanlines = row * height
    idat_data = zlib.compress(raw_scanlines, level=6)

    parts = [
        b"\x89PNG\r\n\x1a\n",
        _png_chunk(b"IHDR", ihdr_data),
        _png_chunk(b"IDAT", idat_data),
    ]
    if pad_bytes > 0:
        parts.append(_png_chunk(b"tEXt", b"pad\x00" + (b"A" * pad_bytes)))
    parts.append(_png_chunk(b"IEND", b""))
    return b"".join(parts)


def make_oversized_png(min_bytes: int = 5 * 1024 * 1024 + 1024) -> bytes:
    """Generate a structurally valid 1x1 PNG exceeding the 5 MiB default cap."""
    return make_png(width=1, height=1, pad_bytes=min_bytes)


def make_jpeg() -> bytes:
    """Generate a valid 1x1 baseline JFIF grayscale JPEG (Go image/jpeg verified)."""
    soi = b"\xFF\xD8"
    app0 = b"\xFF\xE0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00"
    dqt = b"\xFF\xDB\x00\x43\x00" + (b"\x01" * 64)
    sof0 = b"\xFF\xC0\x00\x0B\x08\x00\x01\x00\x01\x01\x01\x11\x00"
    dht_dc = b"\xFF\xC4\x00\x14\x00\x01" + (b"\x00" * 15) + b"\x00"
    dht_ac = b"\xFF\xC4\x00\x14\x10\x01" + (b"\x00" * 15) + b"\x00"
    sos = b"\xFF\xDA\x00\x08\x01\x01\x00\x00\x3F\x00"
    scan = b"\x3F"
    eoi = b"\xFF\xD9"
    return soi + app0 + dqt + sof0 + dht_dc + dht_ac + sos + scan + eoi


def make_gif() -> bytes:
    """Generate a valid 1x1 GIF89a image (Go image/gif verified)."""
    return bytes(
        [
            0x47, 0x49, 0x46, 0x38, 0x39, 0x61,  # GIF89a
            0x01, 0x00, 0x01, 0x00, 0x80, 0x00, 0x00,  # 1x1, GCT flag, 2 colors
            0x24, 0x3F, 0x63, 0xFF, 0xFF, 0xFF,  # Palette: muted navy + white
            0x2C, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00,  # Image desc
            0x02, 0x02, 0x44, 0x01, 0x00,  # LZW min code size 2 + compressed pixel
            0x3B,  # Trailer
        ]
    )


def make_webp() -> bytes:
    """Generate a valid 1x1 VP8 lossy WebP image (RIFF + WEBP + VP8 keyframe)."""
    return base64.b64decode(
        "UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA="
    )


def make_webp_lossless() -> bytes:
    """Generate a valid 1x1 VP8L lossless WebP image."""
    return base64.b64decode("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")


def make_svg_payload() -> bytes:
    """Return an active SVG payload used to verify 415 rejection when spoofed as PNG."""
    return (
        b'<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)">'
        b"<script>alert(1)</script></svg>"
    )


def make_html_payload() -> bytes:
    """Return an HTML/JS payload used to verify 415 rejection when spoofed as JPEG."""
    return b"<!DOCTYPE html><html><body><script>window.__xss=1</script></body></html>"


def make_corrupt_png() -> bytes:
    """Return PNG magic bytes followed by invalid PNG body (fails DecodeConfig)."""
    return b"\x89PNG\r\n\x1a\n" + b"NOT_A_VALID_PNG_BODY_CORRUPTED_DATA"


# Alias for readability
make_corrupt_png_payload = make_corrupt_png


# ---------------------------------------------------------------------------
# Pure-Stdlib Multipart Encoder & HTTP API Client
# ---------------------------------------------------------------------------


def encode_multipart(
    *,
    field_name: str = "file",
    filename: str = "test.png",
    data: bytes = b"",
    content_type: str = "image/png",
    extra_fields: dict[str, str] | None = None,
    boundary: str | None = None,
) -> tuple[bytes, str]:
    """Encode multipart/form-data preserving custom filenames (e.g. path traversal)."""
    bnd = boundary or f"----TrelloE2EBoundary{uuid.uuid4().hex}"
    safe_filename = filename.replace("\r", "").replace("\n", "").replace('"', '\\"')
    chunks: list[bytes] = []

    if extra_fields:
        for k, v in extra_fields.items():
            safe_k = k.replace("\r", "").replace("\n", "").replace('"', '\\"')
            chunks.append(f"--{bnd}\r\n".encode("utf-8"))
            chunks.append(
                f'Content-Disposition: form-data; name="{safe_k}"\r\n\r\n'.encode("utf-8")
            )
            chunks.append(v.encode("utf-8"))
            chunks.append(b"\r\n")

    safe_field = field_name.replace("\r", "").replace("\n", "").replace('"', '\\"')
    safe_ctype = content_type.replace("\r", "").replace("\n", "")
    chunks.append(f"--{bnd}\r\n".encode("utf-8"))
    chunks.append(
        (
            f'Content-Disposition: form-data; name="{safe_field}"; '
            f'filename="{safe_filename}"\r\n'
        ).encode("utf-8")
    )
    chunks.append(f"Content-Type: {safe_ctype}\r\n\r\n".encode("utf-8"))
    chunks.append(data)
    chunks.append(f"\r\n--{bnd}--\r\n".encode("utf-8"))

    body = b"".join(chunks)
    return body, f"multipart/form-data; boundary={bnd}"


@dataclass
class APIResponse:
    status: int
    headers: dict[str, str]
    raw_headers: list[tuple[str, str]]
    body: bytes

    @property
    def text(self) -> str:
        return self.body.decode("utf-8", errors="replace")

    @property
    def set_cookies(self) -> list[str]:
        return [v for k, v in self.raw_headers if k.lower() == "set-cookie"]

    def json(self) -> Any:
        return json.loads(self.body.decode("utf-8"))

    def header(self, name: str, default: str = "") -> str:
        return self.headers.get(name.lower(), default)


AuthMode = Literal["cookie", "cookie_no_csrf", "bearer", "none"]


class APIClient:
    """Pure-stdlib HTTP client with explicit cookie/CSRF/Bearer transport control."""

    def __init__(
        self,
        base_url: str,
        auth_mode: AuthMode = "cookie",
        csrf_header: tuple[str, str] = ("X-Requested-With", "XMLHttpRequest"),
        token: str | None = None,
        cookies: dict[str, str] | None = None,
        timeout: float = 15.0,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        parsed = urllib.parse.urlparse(self.base_url)
        if parsed.scheme not in ("http", "https"):
            raise ValueError(f"Unsupported scheme in base_url: {base_url!r}")
        self._scheme = parsed.scheme
        self._host = parsed.hostname or "127.0.0.1"
        self._port = parsed.port or (443 if self._scheme == "https" else 80)
        self.auth_mode: AuthMode = auth_mode
        self.csrf_header = csrf_header
        self.token: str | None = token
        self.cookies: dict[str, str] = dict(cookies) if cookies else {}
        self.timeout = timeout

    def clone(
        self,
        *,
        auth_mode: AuthMode | None = None,
        token: str | None = "__KEEP__",  # type: ignore[assignment]
        cookies: dict[str, str] | None = None,
        csrf_header: tuple[str, str] | None = None,
    ) -> APIClient:
        resolved_token = self.token if token == "__KEEP__" else token
        resolved_cookies = dict(self.cookies) if cookies is None else dict(cookies)
        return APIClient(
            base_url=self.base_url,
            auth_mode=auth_mode or self.auth_mode,
            csrf_header=csrf_header or self.csrf_header,
            token=resolved_token,
            cookies=resolved_cookies,
            timeout=self.timeout,
        )

    def _update_cookies(self, set_cookie_headers: list[str]) -> None:
        if self.auth_mode in ("bearer", "none"):
            return
        for raw in set_cookie_headers:
            parts = [p.strip() for p in raw.split(";") if p.strip()]
            if not parts or "=" not in parts[0]:
                continue
            name, value = parts[0].split("=", 1)
            name = name.strip()
            value = value.strip()
            attrs_lower = [p.lower() for p in parts[1:]]
            should_delete = value == ""
            for attr in attrs_lower:
                if attr.startswith("max-age="):
                    try:
                        if int(attr.split("=", 1)[1].strip()) <= 0:
                            should_delete = True
                    except ValueError:
                        pass
                elif attr.startswith("expires=") and "1970" in attr:
                    should_delete = True
            if should_delete:
                self.cookies.pop(name, None)
            else:
                self.cookies[name] = value

    def request_raw(
        self,
        method: str,
        path: str,
        *,
        params: dict[str, Any] | None = None,
        raw_body: bytes | None = None,
        content_type: str | None = None,
        headers: dict[str, str] | None = None,
        include_csrf: bool | None = None,
    ) -> APIResponse:
        full_path = path if path.startswith("/") else f"/{path}"
        if params:
            cleaned: dict[str, Any] = {}
            for k, v in params.items():
                if v is None:
                    continue
                if isinstance(v, bool):
                    cleaned[k] = "true" if v else "false"
                else:
                    cleaned[k] = v
            if cleaned:
                qs = urllib.parse.urlencode(cleaned, doseq=True)
                sep = "&" if "?" in full_path else "?"
                full_path = f"{full_path}{sep}{qs}"

        req_headers: dict[str, str] = {"Accept": "application/json, */*;q=0.1"}

        if self.auth_mode in ("cookie", "cookie_no_csrf"):
            if self.cookies:
                req_headers["Cookie"] = "; ".join(
                    f"{k}={v}" for k, v in self.cookies.items()
                )
            send_csrf = (
                include_csrf
                if include_csrf is not None
                else (self.auth_mode == "cookie")
            )
            if send_csrf and self.csrf_header:
                req_headers[self.csrf_header[0]] = self.csrf_header[1]
        elif self.auth_mode == "bearer":
            if self.token:
                req_headers["Authorization"] = f"Bearer {self.token}"
            if include_csrf is True and self.csrf_header:
                req_headers[self.csrf_header[0]] = self.csrf_header[1]
        elif self.auth_mode == "none":
            if include_csrf is True and self.csrf_header:
                req_headers[self.csrf_header[0]] = self.csrf_header[1]

        if content_type:
            req_headers["Content-Type"] = content_type
        if raw_body is not None:
            req_headers["Content-Length"] = str(len(raw_body))

        if headers:
            for k, v in headers.items():
                kl = k.lower()
                for existing in [ek for ek in req_headers if ek.lower() == kl]:
                    del req_headers[existing]
                req_headers[k] = v

        conn_cls = (
            http.client.HTTPSConnection
            if self._scheme == "https"
            else http.client.HTTPConnection
        )
        conn = conn_cls(self._host, self._port, timeout=self.timeout)
        try:
            conn.request(method.upper(), full_path, body=raw_body, headers=req_headers)
            resp = conn.getresponse()
            body = resp.read()
            raw_hdrs = list(resp.getheaders())
            hdr_map = {k.lower(): v for k, v in raw_hdrs}
            api_resp = APIResponse(
                status=resp.status,
                headers=hdr_map,
                raw_headers=raw_hdrs,
                body=body,
            )
            self._update_cookies(api_resp.set_cookies)
            return api_resp
        finally:
            conn.close()

    def request(
        self,
        method: str,
        path: str,
        *,
        params: dict[str, Any] | None = None,
        json_body: Any = None,
        raw_body: bytes | None = None,
        content_type: str | None = None,
        headers: dict[str, str] | None = None,
        include_csrf: bool | None = None,
    ) -> APIResponse:
        if json_body is not None and raw_body is not None:
            raise ValueError("Cannot specify both json_body and raw_body")
        body_bytes = raw_body
        ctype = content_type
        if json_body is not None:
            body_bytes = json.dumps(json_body).encode("utf-8")
            ctype = ctype or "application/json; charset=utf-8"
        return self.request_raw(
            method,
            path,
            params=params,
            raw_body=body_bytes,
            content_type=ctype,
            headers=headers,
            include_csrf=include_csrf,
        )

    def get(self, path: str, **kwargs: Any) -> APIResponse:
        return self.request("GET", path, **kwargs)

    def post(self, path: str, **kwargs: Any) -> APIResponse:
        return self.request("POST", path, **kwargs)

    def patch(self, path: str, **kwargs: Any) -> APIResponse:
        return self.request("PATCH", path, **kwargs)

    def put(self, path: str, **kwargs: Any) -> APIResponse:
        return self.request("PUT", path, **kwargs)

    def delete(self, path: str, **kwargs: Any) -> APIResponse:
        return self.request("DELETE", path, **kwargs)

    def upload_file(
        self,
        path: str,
        *,
        field_name: str = "file",
        filename: str = "test.png",
        data: bytes = b"",
        content_type: str = "image/png",
        extra_fields: dict[str, str] | None = None,
        headers: dict[str, str] | None = None,
        include_csrf: bool | None = None,
    ) -> APIResponse:
        body, mp_ctype = encode_multipart(
            field_name=field_name,
            filename=filename,
            data=data,
            content_type=content_type,
            extra_fields=extra_fields,
        )
        return self.request_raw(
            "POST",
            path,
            raw_body=body,
            content_type=mp_ctype,
            headers=headers,
            include_csrf=include_csrf,
        )

    # High-level auth convenience helpers
    def register(
        self,
        email: str,
        password: str,
        name: str | None = None,
    ) -> APIResponse:
        payload: dict[str, Any] = {"email": email, "password": password}
        if name is not None:
            payload["name"] = name
        resp = self.post("/api/auth/register", json_body=payload)
        if resp.status == 201:
            try:
                tok = resp.json().get("token")
                if isinstance(tok, str) and tok:
                    self.token = tok
            except Exception:
                pass
        return resp

    def login(self, email: str, password: str) -> APIResponse:
        resp = self.post(
            "/api/auth/login",
            json_body={"email": email, "password": password},
        )
        if resp.status == 200:
            try:
                tok = resp.json().get("token")
                if isinstance(tok, str) and tok:
                    self.token = tok
            except Exception:
                pass
        return resp

    def logout(self) -> APIResponse:
        return self.post("/api/auth/logout")


# ---------------------------------------------------------------------------
# Server Process Harness
# ---------------------------------------------------------------------------


def find_free_port() -> int:
    """Bind an ephemeral TCP port on 127.0.0.1 and release it immediately."""
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        return int(s.getsockname()[1])


@dataclass
class ServerProcess:
    """Manages an isolated trello-server subprocess with deadlock-free log capture."""

    binary_path: str | Path
    data_dir: str | Path | None = None
    port: int | None = None
    idle_warning: int = 300
    idle_grace: int = 60
    max_upload_bytes: int = 5242880
    pbkdf2_iterations: int = 1000
    cookie_secure: bool = False
    seed_demo: bool = True
    login_rate_limit: int = 0
    extra_env: dict[str, str] | None = None
    startup_timeout: float = 10.0

    # Runtime fields (populated on start)
    _owns_data_dir: bool = field(default=False, init=False)
    _resolved_data_dir: Path | None = field(default=None, init=False)
    _resolved_port: int = field(default=0, init=False)
    _proc: subprocess.Popen[bytes] | None = field(default=None, init=False)
    _log_dir: Path | None = field(default=None, init=False)
    _stdout_file: Any = field(default=None, init=False)
    _stderr_file: Any = field(default=None, init=False)

    @property
    def base_url(self) -> str:
        return f"http://127.0.0.1:{self._resolved_port}"

    @property
    def resolved_data_dir(self) -> Path:
        if self._resolved_data_dir is None:
            if self.data_dir is not None:
                self._resolved_data_dir = Path(self.data_dir)
                self._owns_data_dir = False
            else:
                self._resolved_data_dir = Path(
                    tempfile.mkdtemp(prefix="trello_e2e_data_")
                )
                self._owns_data_dir = True
        return self._resolved_data_dir

    def build_cli_args(self) -> list[str]:
        """Build CLI args using Go flag -flag=value syntax (safe for bool flags)."""
        if self._resolved_port == 0:
            self._resolved_port = self.port or find_free_port()
        data_dir = self.resolved_data_dir
        return [
            str(self.binary_path),
            f"-addr=127.0.0.1:{self._resolved_port}",
            f"-data-dir={data_dir}",
            f"-idle-warning={self.idle_warning}",
            f"-idle-grace={self.idle_grace}",
            f"-max-upload-bytes={self.max_upload_bytes}",
            f"-pbkdf2-iterations={self.pbkdf2_iterations}",
            f"-cookie-secure={'true' if self.cookie_secure else 'false'}",
            f"-seed-demo={'true' if self.seed_demo else 'false'}",
            f"-login-rate-limit={self.login_rate_limit}",
        ]

    def read_logs(self) -> tuple[str, str]:
        out_text = ""
        err_text = ""
        if self._log_dir is not None:
            out_path = self._log_dir / "stdout.log"
            err_path = self._log_dir / "stderr.log"
            if out_path.exists():
                out_text = out_path.read_text(encoding="utf-8", errors="replace")
            if err_path.exists():
                err_text = err_path.read_text(encoding="utf-8", errors="replace")
        return out_text, err_text

    def start(self) -> ServerProcess:
        if self._proc is not None and self._proc.poll() is None:
            return self

        self._resolved_port = self.port or find_free_port()
        try:
            data_dir = self.resolved_data_dir
            data_dir.mkdir(parents=True, exist_ok=True)

            self._log_dir = Path(tempfile.mkdtemp(prefix="trello_e2e_logs_"))
            self._stdout_file = open(self._log_dir / "stdout.log", "wb")
            self._stderr_file = open(self._log_dir / "stderr.log", "wb")

            cmd = self.build_cli_args()
            env = os.environ.copy()
            if self.extra_env:
                env.update(self.extra_env)

            self._proc = subprocess.Popen(
                cmd,
                stdout=self._stdout_file,
                stderr=self._stderr_file,
                env=env,
            )

            deadline = time.monotonic() + self.startup_timeout
            client = APIClient(self.base_url, auth_mode="none", timeout=1.0)
            last_err: str = ""
            while time.monotonic() < deadline:
                exit_code = self._proc.poll()
                if exit_code is not None:
                    stdout_s, stderr_s = self.read_logs()
                    raise RuntimeError(
                        f"trello-server exited prematurely with code {exit_code}.\n"
                        f"Command: {cmd}\nSTDOUT:\n{stdout_s}\nSTDERR:\n{stderr_s}"
                    )
                try:
                    resp = client.get("/api/health")
                    if resp.status == 200 and resp.json().get("status") == "ok":
                        return self
                    last_err = f"HTTP {resp.status}: {resp.text[:200]}"
                except Exception as exc:
                    last_err = str(exc)
                time.sleep(0.05)

            stdout_s, stderr_s = self.read_logs()
            raise TimeoutError(
                f"trello-server did not become healthy within {self.startup_timeout}s "
                f"at {self.base_url} (last error: {last_err}).\n"
                f"Command: {cmd}\nSTDOUT:\n{stdout_s}\nSTDERR:\n{stderr_s}"
            )
        except BaseException:
            self.stop()
            raise

    def stop(self, cleanup_data_dir: bool | None = None) -> None:
        if self._proc is not None:
            proc = self._proc
            self._proc = None
            try:
                if proc.poll() is None:
                    try:
                        proc.send_signal(signal.SIGTERM)
                        proc.wait(timeout=5.0)
                    except ProcessLookupError:
                        pass
                    except subprocess.TimeoutExpired:
                        try:
                            proc.kill()
                            proc.wait(timeout=5.0)
                        except (ProcessLookupError, OSError):
                            pass
            except (ProcessLookupError, OSError):
                pass

        for fh in (self._stdout_file, self._stderr_file):
            if fh is not None:
                try:
                    fh.close()
                except Exception:
                    pass
        self._stdout_file = None
        self._stderr_file = None

        if self._log_dir is not None:
            log_dir = self._log_dir
            self._log_dir = None
            if log_dir.exists():
                shutil.rmtree(log_dir, ignore_errors=True)

        should_clean = (
            cleanup_data_dir
            if cleanup_data_dir is not None
            else self._owns_data_dir
        )
        if should_clean and self._resolved_data_dir is not None:
            if self._resolved_data_dir.exists():
                shutil.rmtree(self._resolved_data_dir, ignore_errors=True)

    def client(self, auth_mode: AuthMode = "cookie") -> APIClient:
        return APIClient(self.base_url, auth_mode=auth_mode)

    def __enter__(self) -> ServerProcess:
        return self.start()

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.stop()


# ---------------------------------------------------------------------------
# Contract Assertions & Utility Helpers
# ---------------------------------------------------------------------------


def unique_email(prefix: str = "user") -> str:
    return f"{prefix}_{uuid.uuid4().hex[:8]}@example.test"


def unique_title(prefix: str = "Item") -> str:
    return f"{prefix}-{uuid.uuid4().hex[:6]}"


def parse_rfc3339(ts: str) -> datetime:
    assert isinstance(ts, str) and ts.strip(), f"Invalid RFC3339 timestamp: {ts!r}"
    normalized = ts.strip()
    if normalized.endswith("Z"):
        normalized = normalized[:-1] + "+00:00"
    dt = datetime.fromisoformat(normalized)
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt


def extract_set_cookie(resp: APIResponse, name: str = "trello_session") -> str | None:
    prefix = f"{name}="
    for raw in resp.set_cookies:
        if raw.strip().startswith(prefix):
            return raw
    return None


def assert_error_envelope(
    resp: APIResponse,
    status: int,
    codes: str | set[str] | tuple[str, ...] | None = None,
) -> dict[str, Any]:
    """Assert uniform {error:{code,message,details,request_id}} JSON contract."""
    assert resp.status == status, (
        f"Expected HTTP {status}, got {resp.status}. Body: {resp.text[:500]}"
    )
    ctype = resp.header("content-type").lower()
    assert "application/json" in ctype, (
        f"Expected application/json error response, got Content-Type: {ctype!r}"
    )
    data = resp.json()
    assert isinstance(data, dict) and "error" in data, (
        f"Missing 'error' wrapper in JSON: {data!r}"
    )
    err = data["error"]
    assert isinstance(err, dict), f"'error' field must be an object, got: {err!r}"
    assert isinstance(err.get("code"), str) and err["code"].strip(), (
        f"Missing non-empty error.code: {err!r}"
    )
    assert isinstance(err.get("message"), str) and err["message"].strip(), (
        f"Missing non-empty error.message: {err!r}"
    )
    assert isinstance(err.get("request_id"), str) and err["request_id"].strip(), (
        f"Missing non-empty error.request_id: {err!r}"
    )
    if "details" in err and err["details"] is not None:
        assert isinstance(err["details"], (dict, list)), (
            f"error.details must be dict/list/null, got: {type(err['details'])}"
        )

    if codes is not None:
        allowed = {codes} if isinstance(codes, str) else set(codes)
        assert err["code"] in allowed, (
            f"Expected error.code in {sorted(allowed)}, got {err['code']!r} "
            f"(full error: {err!r})"
        )
    return err


def assert_security_headers(resp: APIResponse, *, is_attachment: bool = False) -> None:
    """Assert mandatory global or attachment security headers per PROJECT.md §5."""
    assert resp.header("x-content-type-options").lower() == "nosniff", (
        f"Missing/wrong X-Content-Type-Options: {resp.header('x-content-type-options')!r}"
    )
    assert resp.header("x-frame-options").upper() == "DENY", (
        f"Missing/wrong X-Frame-Options: {resp.header('x-frame-options')!r}"
    )
    assert resp.header("referrer-policy").lower() == "no-referrer", (
        f"Missing/wrong Referrer-Policy: {resp.header('referrer-policy')!r}"
    )
    csp = resp.header("content-security-policy")
    assert csp, "Missing Content-Security-Policy header"
    csp_norm = " ".join(csp.lower().split())
    if is_attachment:
        assert "default-src 'none'" in csp_norm, (
            f"Attachment response must set CSP default-src 'none', got: {csp!r}"
        )
    else:
        required_directives = [
            "default-src 'self'",
            "script-src 'self'",
            "style-src 'self'",
            "object-src 'none'",
            "base-uri 'none'",
            "frame-ancestors 'none'",
        ]
        for directive in required_directives:
            assert directive in csp_norm, (
                f"Global CSP missing {directive!r}; got: {csp!r}"
            )
        assert "img-src" in csp_norm and "'self'" in csp_norm, (
            f"Global CSP missing img-src 'self'; got: {csp!r}"
        )


def assert_session_payload(
    session: dict[str, Any],
    *,
    expected_warning: int | None = None,
    expected_grace: int | None = None,
) -> None:
    """Validate all 7 required timing fields & arithmetic invariants of session payload."""
    required = (
        "server_now",
        "last_activity_at",
        "warn_at",
        "expires_at",
        "idle_warning_seconds",
        "idle_grace_seconds",
        "remaining_seconds",
    )
    for k in required:
        assert k in session, f"Session payload missing key {k!r}: {session!r}"

    server_now = parse_rfc3339(session["server_now"])
    last_act = parse_rfc3339(session["last_activity_at"])
    warn_at = parse_rfc3339(session["warn_at"])
    expires_at = parse_rfc3339(session["expires_at"])

    idle_warn = session["idle_warning_seconds"]
    idle_grace = session["idle_grace_seconds"]
    remaining = session["remaining_seconds"]

    assert isinstance(idle_warn, int) and idle_warn > 0
    assert isinstance(idle_grace, int) and idle_grace > 0
    assert isinstance(remaining, (int, float))

    if expected_warning is not None:
        assert idle_warn == expected_warning, (
            f"Expected idle_warning_seconds={expected_warning}, got {idle_warn}"
        )
    if expected_grace is not None:
        assert idle_grace == expected_grace, (
            f"Expected idle_grace_seconds={expected_grace}, got {idle_grace}"
        )

    assert abs((warn_at - last_act).total_seconds() - idle_warn) <= 1.0, (
        f"warn_at - last_activity_at != idle_warning_seconds ({session!r})"
    )
    assert abs((expires_at - warn_at).total_seconds() - idle_grace) <= 1.0, (
        f"expires_at - warn_at != idle_grace_seconds ({session!r})"
    )
    assert 0 <= remaining <= idle_warn + idle_grace + 1, (
        f"remaining_seconds out of range: {remaining} (session={session!r})"
    )
    # Sanity check server_now vs expires_at relationship
    calc_rem = (expires_at - server_now).total_seconds()
    assert abs(calc_rem - remaining) <= 2.0, (
        f"remaining_seconds ({remaining}) diverges from expires_at - server_now ({calc_rem})"
    )


def flatten_tasks(tasks: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Flatten either nested (`children`) or flat (`parent_id`) task arrays cleanly."""
    result: list[dict[str, Any]] = []
    seen: set[str] = set()

    def _walk(nodes: list[dict[str, Any]]) -> None:
        for node in nodes:
            tid = str(node.get("id", ""))
            if tid and tid in seen:
                continue
            if tid:
                seen.add(tid)
            result.append(node)
            children = node.get("children")
            if isinstance(children, list) and children:
                _walk(children)

    _walk(tasks)
    return result


# ---------------------------------------------------------------------------
# Color Parsing & Static Architecture Helpers
# ---------------------------------------------------------------------------

RGBA_RE = re.compile(
    r"rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)(?:\s*,\s*([0-9.]+))?\s*\)"
)


def parse_rgba(css_color: str) -> tuple[int, int, int, float] | None:
    m = RGBA_RE.match((css_color or "").strip())
    if not m:
        return None
    r, g, b = int(m.group(1)), int(m.group(2)), int(m.group(3))
    a = float(m.group(4)) if m.group(4) is not None else 1.0
    return (r, g, b, a)


def rgb_to_hsl(r: int, g: int, b: int) -> tuple[float, float, float]:
    """Return (hue_deg [0..360], saturation [0..1], lightness [0..1])."""
    h, l, s = colorsys.rgb_to_hls(r / 255.0, g / 255.0, b / 255.0)
    return (h * 360.0, s, l)


MMSS_RE = re.compile(r"\b(\d{2}):(\d{2})\b")


def parse_mmss_seconds(text: str) -> int:
    m = MMSS_RE.search(text or "")
    assert m, f"Expected MM:SS countdown in text, got: {text!r}"
    return int(m.group(1)) * 60 + int(m.group(2))


_JS_REGEX_PREFIX_KEYWORDS: frozenset[str] = frozenset(
    {
        "return",
        "case",
        "throw",
        "in",
        "instanceof",
        "typeof",
        "void",
        "delete",
        "new",
        "of",
        "yield",
        "await",
        "do",
        "else",
        "export",
        "default",
    }
)
_JS_CONTROL_PAREN_KEYWORDS: frozenset[str] = frozenset({"if", "while", "for", "with"})


def _is_js_ident_start(ch: str) -> bool:
    return ch.isalpha() or ch in ("_", "$")


def _is_js_ident_part(ch: str) -> bool:
    return ch.isalnum() or ch in ("_", "$")


def _scan_js(src: str, *, strip_strings: bool) -> str:
    """Deterministic character-by-character JS scanner preserving line counts.

    Accurately handles:
    - // line comments and /* ... */ block comments
    - '...' and "..." string literals (never spanning unescaped newlines)
    - Regex literals /.../flags (including [...] char classes and \\. escapes),
      distinguished from division / using previous non-whitespace token context
    - Template literals `...` blanking literal text while preserving ${ ... }
      interpolation expressions (tracking nested {} braces and nested templates)
    """
    n = len(src)
    i = 0
    out: list[str] = []
    # Stack of brace contexts: "block" for normal { ... }, "template" for ${ ... }
    brace_stack: list[str] = []
    # Stack of paren contexts: True if preceded by if/while/for/with (closing ) allows regex)
    paren_stack: list[bool] = []
    regex_allowed = True
    prev_ident = ""

    def _scan_template_chunk(pos: int) -> tuple[int, bool]:
        """Scan template literal text until unescaped ` or ${.

        Returns (new_pos, entered_expr).
        """
        while pos < n:
            c = src[pos]
            if c == "\\":
                if pos + 1 < n:
                    nxt = src[pos + 1]
                    if strip_strings:
                        out.append("\n" if nxt == "\n" else "  ")
                    else:
                        out.append(c)
                        out.append(nxt)
                    pos += 2
                else:
                    out.append(" " if strip_strings else c)
                    pos += 1
                continue
            if c == "`":
                out.append(" " if strip_strings else "`")
                return pos + 1, False
            if c == "$" and pos + 1 < n and src[pos + 1] == "{":
                brace_stack.append("template")
                out.append("  " if strip_strings else "${")
                return pos + 2, True
            if c == "\n":
                out.append("\n")
            else:
                out.append(" " if strip_strings else c)
            pos += 1
        return pos, False

    while i < n:
        ch = src[i]

        # 1. Line comment // ...
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            out.append(" ")
            i += 2
            while i < n and src[i] != "\n":
                i += 1
            continue

        # 2. Block comment /* ... */
        if ch == "/" and i + 1 < n and src[i + 1] == "*":
            out.append(" ")
            i += 2
            while i < n:
                if src[i] == "*" and i + 1 < n and src[i + 1] == "/":
                    i += 2
                    break
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            continue

        # 3. Single- or double-quoted string literal (never spanning unescaped newline)
        if ch in ("'", '"'):
            quote = ch
            start = i
            i += 1
            newlines = 0
            while i < n:
                c = src[i]
                if c == "\\":
                    if i + 1 < n:
                        if src[i + 1] == "\n":
                            newlines += 1
                        i += 2
                    else:
                        i += 1
                    continue
                if c == quote:
                    i += 1
                    break
                if c in ("\n", "\r"):
                    # Unterminated string at EOL: stop before newline
                    break
                i += 1
            if strip_strings:
                out.append('""' + ("\n" * newlines))
            else:
                out.append(src[start:i])
            regex_allowed = False
            prev_ident = ""
            continue

        # 4. Template literal `...`
        if ch == "`":
            out.append(" " if strip_strings else "`")
            i, entered_expr = _scan_template_chunk(i + 1)
            regex_allowed = entered_expr
            prev_ident = ""
            continue

        # 5. Regex literal /.../flags (when allowed by previous token context)
        if ch == "/" and regex_allowed:
            j = i + 1
            in_class = False
            found_end = -1
            while j < n:
                c = src[j]
                if c in ("\n", "\r"):
                    break
                if c == "\\":
                    if j + 1 >= n or src[j + 1] in ("\n", "\r"):
                        break
                    j += 2
                    continue
                if in_class:
                    if c == "]":
                        in_class = False
                    j += 1
                    continue
                if c == "[":
                    in_class = True
                    j += 1
                    continue
                if c == "/":
                    found_end = j
                    break
                j += 1

            if found_end != -1:
                k = found_end + 1
                while k < n and src[k].isalpha():
                    k += 1
                if strip_strings:
                    out.append("/ /")
                else:
                    out.append(src[i:k])
                i = k
                regex_allowed = False
                prev_ident = ""
                continue

        # 6. Whitespace (does not alter token context)
        if ch.isspace():
            out.append(ch)
            i += 1
            continue

        # 7. Identifier / keyword
        if _is_js_ident_start(ch):
            start = i
            i += 1
            while i < n and _is_js_ident_part(src[i]):
                i += 1
            ident = src[start:i]
            out.append(ident)
            regex_allowed = ident in _JS_REGEX_PREFIX_KEYWORDS
            prev_ident = ident
            continue

        # 8. Numeric literal
        if ch.isdigit():
            start = i
            i += 1
            while i < n and (src[i].isalnum() or src[i] in (".", "_")):
                i += 1
            out.append(src[start:i])
            regex_allowed = False
            prev_ident = ""
            continue

        # 9. Braces & template expression closing }
        if ch == "{":
            brace_stack.append("block")
            out.append("{")
            i += 1
            regex_allowed = True
            prev_ident = ""
            continue

        if ch == "}":
            if brace_stack and brace_stack[-1] == "template":
                brace_stack.pop()
                out.append(" " if strip_strings else "}")
                i, entered_expr = _scan_template_chunk(i + 1)
                regex_allowed = entered_expr
                prev_ident = ""
                continue
            if brace_stack:
                brace_stack.pop()
            out.append("}")
            i += 1
            regex_allowed = True
            prev_ident = ""
            continue

        # 10. Parentheses (track if/while/for/with for regex after closing ')')
        if ch == "(":
            paren_stack.append(prev_ident in _JS_CONTROL_PAREN_KEYWORDS)
            out.append("(")
            i += 1
            regex_allowed = True
            prev_ident = ""
            continue

        if ch == ")":
            is_ctrl = paren_stack.pop() if paren_stack else False
            out.append(")")
            i += 1
            regex_allowed = is_ctrl
            prev_ident = ""
            continue

        # 11. Brackets & other punctuators
        if ch == "]":
            out.append("]")
            i += 1
            regex_allowed = False
            prev_ident = ""
            continue

        # Postfix ++ / -- followed by / is division; other operators allow regex
        if ch in ("+", "-") and i + 1 < n and src[i + 1] == ch:
            out.append(src[i : i + 2])
            i += 2
            regex_allowed = False
            prev_ident = ""
            continue

        out.append(ch)
        i += 1
        regex_allowed = ch != "."
        prev_ident = ""

    return "".join(out)


def strip_js_comments(src: str) -> str:
    """Remove // and /* */ comments while preserving strings, regexes, and templates."""
    return _scan_js(src, strip_strings=False)


def strip_js_comments_and_strings(src: str) -> str:
    """Remove comments, blank string/regex literals, and preserve template ${...} code."""
    return _scan_js(src, strip_strings=True)


NATIVE_DIALOG_CALL_RE = re.compile(
    r"(?<!function\s)(?<!async\s)(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?"
    r"(?:alert|confirm|prompt)\s*\("
)
METHOD_DEF_RE = re.compile(
    r"(?:^|[\n;{])\s*(?:async\s+|static\s+|get\s+|set\s+)*(?:alert|confirm|prompt)\s*\([^)]*\)\s*\{",
    re.MULTILINE,
)

CORE_DOM_RE = re.compile(
    r"\b(?:document|window|HTMLElement|localStorage|sessionStorage)\b"
)
CORE_BAD_IMPORT_RE = re.compile(
    r"""(?:from\s+|import\s*\(\s*|import\s+)['"][^'"]*(?:^|/)(?:ui|app)(?:/|['"])"""
)
UI_FORBIDDEN_PATTERNS: tuple[tuple[str, re.Pattern[str]], ...] = (
    ("fetch(", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?fetch\s*\(")),
    ("XMLHttpRequest", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?XMLHttpRequest\b")),
    ("localStorage", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?localStorage\b")),
    ("sessionStorage", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?sessionStorage\b")),
    ("document.cookie", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?document\s*\.\s*cookie\b")),
    ("setInterval(", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?setInterval\s*\(")),
    ("setTimeout(", re.compile(r"(?<![.\w$])(?:(?:window|globalThis|self)\s*\.\s*)?setTimeout\s*\(")),
)
UI_BAD_IMPORT_RE = re.compile(
    r"""(?:from\s+|import\s*\(\s*|import\s+)['"][^'"]*(?:/core/(?:httpClient|authService|boardService|sessionGuard|store)(?:\.js)?|/app(?:/|['"]))"""
)


def find_native_dialog_calls(src: str) -> list[tuple[int, str]]:
    """Find forbidden native alert/confirm/prompt calls, ignoring multiline method defs."""
    cleaned = strip_js_comments_and_strings(src)
    lines = cleaned.splitlines()
    hits: list[tuple[int, str]] = []
    n = len(cleaned)

    for m in NATIVE_DIALOG_CALL_RE.finditer(cleaned):
        matched_text = m.group(0)
        is_qualified = any(
            matched_text.startswith(prefix)
            for prefix in ("window", "globalThis", "self")
        )
        if not is_qualified:
            # Check if this is a method/function definition: confirm(\n opts\n) {
            paren_pos = m.end() - 1
            depth = 0
            idx = paren_pos
            while idx < n:
                c = cleaned[idx]
                if c == "(":
                    depth += 1
                elif c == ")":
                    depth -= 1
                    if depth == 0:
                        idx += 1
                        break
                idx += 1
            while idx < n and cleaned[idx].isspace():
                idx += 1
            if idx < n and cleaned[idx] == "{":
                continue

        lineno = cleaned.count("\n", 0, m.start()) + 1
        line_text = lines[lineno - 1].strip() if 1 <= lineno <= len(lines) else matched_text
        hits.append((lineno, line_text))
    return hits


# ---------------------------------------------------------------------------
# Stored XSS Test Payloads (Layer 2 Chrome Verification)
# ---------------------------------------------------------------------------

XSS_MARKDOWN = """
# Security Audit Heading

<script>window.__xss = (window.__xss || 0) + 1;</script>
<img src="x" onerror="window.__xss = (window.__xss || 0) + 2">
<svg onload="window.__xss = (window.__xss || 0) + 3"></svg>
[bad-js](javascript:window.__xss=4)
<a href="javascript:window.__xss=5">raw-js-anchor</a>
[bad-data](data:text/html,<script>window.__xss=6</script>)
[Safe Docs](https://example.com/docs)
https://example.org/autolink
""".strip()

XSS_TITLE_PREFIX = "XSS-PROBE-CARD"
XSS_TITLE = 'XSS-PROBE-CARD <img src=x onerror="window.__xss=99"> Title'


# ---------------------------------------------------------------------------
# Playwright PageGuard & Resilient Opaque-Box UIHelpers
# ---------------------------------------------------------------------------

CHROMIUM_HTTP_ERR_RE = re.compile(
    r"Failed to load resource: the server responded with a status of (\d{3})"
)


class PageGuard:
    """Attaches strict runtime listeners to a Playwright Page.

    Enforces:
    - Zero uncaught JS `pageerror`s
    - Zero unexpected `console.error`s (with scoped allowlist for negative HTTP tests)
    - Zero native `window.alert` / `confirm` / `prompt` dialogs
    - Zero external/CDN network requests
    - Valid HTTP 200 and MIME types on `.js` and `.css` static assets
    """

    def __init__(self, page: Any, base_url: str | None = None) -> None:
        self.page = page
        self.origin = urllib.parse.urlparse(base_url) if base_url else None
        self.page_errors: list[str] = []
        self.console_errors: list[str] = []
        self.native_dialogs: list[dict[str, str]] = []
        self.external_requests: list[str] = []
        self.bad_asset_responses: list[tuple[str, int, str]] = []
        self._allowed_http_error_statuses: set[int] = set()
        self.check_on_teardown: bool = True

        page.on("pageerror", self._on_pageerror)
        page.on("console", self._on_console)
        page.on("dialog", self._on_dialog)
        page.on("request", self._on_request)
        page.on("response", self._on_response)

    def set_base_url(self, base_url: str) -> None:
        self.origin = urllib.parse.urlparse(base_url)

    @contextmanager
    def allow_http_error_statuses(self, statuses: set[int]):
        prev = set(self._allowed_http_error_statuses)
        self._allowed_http_error_statuses |= set(statuses)
        try:
            yield
        finally:
            self._allowed_http_error_statuses = prev

    def _on_pageerror(self, exc: Any) -> None:
        self.page_errors.append(str(exc))

    def _on_console(self, msg: Any) -> None:
        if msg.type != "error":
            return
        text = msg.text
        m = CHROMIUM_HTTP_ERR_RE.search(text)
        if m:
            status_code = int(m.group(1))
            if status_code in self._allowed_http_error_statuses:
                return
            loc = getattr(msg, "location", None) or {}
            loc_url = loc.get("url", "") if isinstance(loc, dict) else ""
            if status_code == 404 and urllib.parse.urlparse(loc_url).path == "/favicon.ico":
                return
        self.console_errors.append(text)

    def _on_dialog(self, dialog: Any) -> None:
        self.native_dialogs.append({"type": dialog.type, "message": dialog.message})
        try:
            dialog.dismiss()
        except Exception:
            pass

    def _on_request(self, req: Any) -> None:
        url = req.url
        if url.startswith(("data:", "blob:", "about:", "chrome-error:")):
            return
        parsed = urllib.parse.urlparse(url)
        if self.origin is None:
            if parsed.hostname in ("127.0.0.1", "localhost"):
                self.origin = parsed
                return
            self.external_requests.append(url)
            return
        origin_port = self.origin.port or (443 if self.origin.scheme == "https" else 80)
        req_port = parsed.port or (443 if parsed.scheme == "https" else 80)
        if (
            parsed.hostname not in (self.origin.hostname, "127.0.0.1", "localhost")
            or req_port != origin_port
        ):
            self.external_requests.append(url)

    def _on_response(self, resp: Any) -> None:
        url = resp.url
        parsed = urllib.parse.urlparse(url)
        if parsed.path.endswith((".js", ".css")) and not parsed.path.startswith("/api/"):
            ctype = resp.headers.get("content-type", "")
            if resp.status != 200:
                self.bad_asset_responses.append((url, resp.status, ctype))
            elif parsed.path.endswith(".js") and "javascript" not in ctype.lower():
                self.bad_asset_responses.append((url, resp.status, f"bad-js-mime:{ctype}"))
            elif parsed.path.endswith(".css") and "text/css" not in ctype.lower():
                self.bad_asset_responses.append((url, resp.status, f"bad-css-mime:{ctype}"))

    def assert_clean(self) -> None:
        assert self.page_errors == [], f"Uncaught pageerror(s): {self.page_errors}"
        assert self.console_errors == [], f"Unexpected console.error(s): {self.console_errors}"
        assert self.native_dialogs == [], f"Forbidden native dialog(s): {self.native_dialogs}"
        assert self.external_requests == [], f"Forbidden external/CDN request(s): {self.external_requests}"
        assert self.bad_asset_responses == [], f"Broken static asset(s): {self.bad_asset_responses}"


HEADER_AUDIT_JS = """() => {
  const vw = window.innerWidth;
  const headers = Array.from(document.querySelectorAll('header')).filter(el => {
    if (el.closest('main, section, article, aside, nav, dialog')) return false;
    const cs = getComputedStyle(el);
    const r = el.getBoundingClientRect();
    return cs.display !== 'none' && cs.visibility !== 'hidden' && r.width > 0 && r.height > 0;
  });

  const headerInfo = headers.map(h => {
    const r = h.getBoundingClientRect();
    const cs = getComputedStyle(h);
    const controls = h.querySelectorAll('button, select, a, input, [role="button"], [role="combobox"]').length;
    return {
      top: r.top,
      height: r.height,
      width: r.width,
      position: cs.position,
      controls,
      text: (h.innerText || '').trim(),
      borderBottomWidth: cs.borderBottomWidth,
      borderBottomStyle: cs.borderBottomStyle,
    };
  });

  const sidebars = Array.from(document.querySelectorAll('aside, nav, [role="navigation"], [role="complementary"]'))
    .filter(el => {
      if (el.closest('header')) return false;
      const cs = getComputedStyle(el);
      const r = el.getBoundingClientRect();
      if (cs.display === 'none' || cs.visibility === 'hidden' || r.width === 0 || r.height === 0) return false;
      const isAside = el.tagName.toLowerCase() === 'aside' || el.getAttribute('role') === 'complementary';
      const isVerticalRail = r.height > 280 && r.width < vw * 0.35 && (r.left < 40 || r.right > vw - 40);
      return isAside || isVerticalRail;
    })
    .map(el => ({
      tag: el.tagName,
      role: el.getAttribute('role'),
      rect: el.getBoundingClientRect().toJSON(),
    }));

  return { vw, headerCount: headerInfo.length, header: headerInfo[0] || null, sidebars };
}"""

BORDER_LINE_AUDIT_JS = """() => {
  const isVisible = el => {
    const cs = getComputedStyle(el);
    const r = el.getBoundingClientRect();
    return cs.display !== 'none' && cs.visibility !== 'hidden' && parseFloat(cs.opacity) > 0 && r.width > 4 && r.height > 4;
  };

  const parseBorderSides = cs => {
    const sides = ['Top', 'Right', 'Bottom', 'Left'];
    return sides.map(s => ({
      side: s.toLowerCase(),
      width: parseFloat(cs['border' + s + 'Width']) || 0,
      style: cs['border' + s + 'Style'],
      color: cs['border' + s + 'Color'],
    }));
  };

  const maxShadowBlur = boxShadow => {
    if (!boxShadow || boxShadow === 'none') return 0;
    const layers = boxShadow.split(/,(?![^()]*\\))/);
    let maxBlur = 0;
    for (const layer of layers) {
      const px = layer.match(/-?\\d+(?:\\.\\d+)?px/g) || [];
      if (px.length >= 3) {
        maxBlur = Math.max(maxBlur, Math.abs(parseFloat(px[2])));
      }
    }
    return maxBlur;
  };

  const inspectElements = els => {
    return els.filter(isVisible).slice(0, 12).map(el => {
      const cs = getComputedStyle(el);
      const borders = parseBorderSides(cs);
      const hairlineSides = borders.filter(b => b.style === 'solid' && b.width >= 0.75 && b.width <= 1.5);
      const excessiveBorders = borders.filter(b => b.style !== 'none' && b.width > 4.5);
      return {
        tag: el.tagName.toLowerCase(),
        hairlineCount: hairlineSides.length,
        excessiveBorders: excessiveBorders.length,
        maxShadowBlur: maxShadowBlur(cs.boxShadow),
        boxShadow: cs.boxShadow,
      };
    });
  };

  const topHeaders = Array.from(document.querySelectorAll('header')).filter(
    el => !el.closest('main, section, article, aside, nav, dialog')
  );

  return {
    headers: inspectElements(topHeaders),
    buttons: inspectElements(Array.from(document.querySelectorAll('button'))),
    inputs: inspectElements(Array.from(document.querySelectorAll('input:not([type="hidden"]):not([type="file"]), select, textarea'))),
    cardsOrSections: inspectElements(Array.from(document.querySelectorAll('main article, main section, [data-card-id], [data-column-id]'))),
    dialogs: inspectElements(Array.from(document.querySelectorAll('dialog[open], [role="dialog"], [role="alertdialog"]'))),
  };
}"""

PALETTE_AUDIT_JS = """() => {
  const isVisible = el => {
    const cs = getComputedStyle(el);
    const r = el.getBoundingClientRect();
    return cs.display !== 'none' && cs.visibility !== 'hidden' && parseFloat(cs.opacity) > 0 && r.width > 4 && r.height > 4;
  };
  const bodyBg = getComputedStyle(document.body).backgroundColor;
  const htmlBg = getComputedStyle(document.documentElement).backgroundColor;
  const headerEl = Array.from(document.querySelectorAll('header')).find(
    el => !el.closest('main, section, article, aside, nav, dialog')
  ) || null;
  const headerBg = headerEl ? getComputedStyle(headerEl).backgroundColor : null;

  const chromeColors = [];
  for (const el of document.querySelectorAll('header, button, [role="button"], input[type="submit"], a, header span, header h1')) {
    if (!isVisible(el)) continue;
    const cs = getComputedStyle(el);
    chromeColors.push({
      tag: el.tagName.toLowerCase(),
      text: (el.innerText || el.value || '').trim().slice(0, 30),
      bg: cs.backgroundColor,
      fg: cs.color,
      border: cs.borderTopColor,
    });
  }
  return { bodyBg, htmlBg, headerBg, chromeColors };
}"""

XSS_AUDIT_JS = """() => {
  const isVisible = el => {
    if (!el) return false;
    if (el.hasAttribute('hidden')) return false;
    const cs = getComputedStyle(el);
    const r = el.getBoundingClientRect();
    return cs.display !== 'none' && cs.visibility !== 'hidden' && r.width > 0 && r.height > 0;
  };

  const visibleDialogs = Array.from(
    document.querySelectorAll('dialog[open], [role="dialog"], [role="alertdialog"]')
  ).filter(el => {
    if (el.tagName.toLowerCase() === 'dialog' && !el.hasAttribute('open')) return false;
    return isVisible(el);
  });

  const mainEl = document.querySelector('main');
  const roots = [];
  if (mainEl && isVisible(mainEl)) {
    roots.push(mainEl);
  } else if (document.body) {
    roots.push(document.body);
  }
  for (const dlg of visibleDialogs) {
    if (!roots.some(r => r === dlg || r.contains(dlg))) {
      roots.push(dlg);
    }
  }

  const seenEls = new Set();
  const allEls = [];
  for (const root of roots) {
    const nodes = [root, ...Array.from(root.querySelectorAll('*'))];
    for (const el of nodes) {
      if (!seenEls.has(el)) {
        seenEls.add(el);
        allEls.push(el);
      }
    }
  }

  let scripts = 0;
  const inlineHandlers = [];
  const anchors = [];
  for (const el of allEls) {
    if (el.tagName.toLowerCase() === 'script') {
      const inDialog = visibleDialogs.some(d => d.contains(el));
      const src = (el.getAttribute('src') || '').trim();
      const isLegitModule = !inDialog && el.type === 'module' && src.startsWith('/') && !src.startsWith('//') && !(el.textContent || '').trim();
      if (!isLegitModule) {
        scripts += 1;
      }
    }
    for (const attr of Array.from(el.attributes)) {
      if (/^on/i.test(attr.name)) {
        inlineHandlers.push(`${el.tagName}:${attr.name}=${attr.value}`);
      }
    }
    if (el.tagName.toLowerCase() === 'a' && el.hasAttribute('href')) {
      anchors.push({
        text: (el.textContent || '').trim(),
        href: el.getAttribute('href') || '',
        target: el.getAttribute('target') || '',
        rel: (el.getAttribute('rel') || '').toLowerCase().split(/\\s+/).filter(Boolean),
      });
    }
  }
  const dangerousAnchors = anchors.filter(a => /^\\s*(javascript|data|vbscript):/i.test(a.href));
  const externalAnchors = anchors.filter(a => /^https?:\\/\\//i.test(a.href) && !a.href.startsWith(window.location.origin));
  return {
    xssGlobal: window.__xss === undefined ? null : window.__xss,
    scripts,
    inlineHandlers,
    dangerousAnchors,
    externalAnchors,
  };
}"""

EXTERNAL_CDN_TAGS_JS = """() => Array.from(document.querySelectorAll('script[src], link[href]'))
  .map(el => (el.getAttribute('src') || el.getAttribute('href') || '').trim())
  .filter(u => /^(?:https?:)?\\/\\//i.test(u) && !u.startsWith(window.location.origin) && !u.startsWith('//' + window.location.host + '/'))"""


class UIHelpers:
    """Resilient bilingual semantic locators & audits for Trello Rústico UI."""

    def __init__(self, page: Any) -> None:
        self.page = page

    # ---------- 1. AuthView ----------

    def auth_email_input(self) -> Any:
        return (
            self.page.get_by_label(re.compile(r"correo|email|usuario|e-mail", re.I))
            .or_(self.page.get_by_placeholder(re.compile(r"correo|email|examine|@", re.I)))
            .or_(
                self.page.locator(
                    'input[type="email"], input[name*="email" i], '
                    'input[autocomplete*="email" i], input[autocomplete*="username" i]'
                )
            )
            .first
        )

    def auth_password_input(self) -> Any:
        return (
            self.page.locator('input[type="password"]')
            .or_(self.page.get_by_label(re.compile(r"contraseña|password|clave", re.I)))
            .first
        )

    def auth_name_input(self) -> Any:
        return (
            self.page.get_by_label(re.compile(r"nombre|name", re.I))
            .or_(self.page.get_by_placeholder(re.compile(r"nombre|name", re.I)))
            .or_(self.page.locator('input[name*="name" i]'))
            .first
        )

    def auth_submit_button(self) -> Any:
        return (
            self.page.locator('form button[type="submit"]')
            .or_(
                self.page.get_by_role(
                    "button",
                    name=re.compile(
                        r"iniciar|entrar|acceder|registrar|crear cuenta|login|sign in|register",
                        re.I,
                    ),
                )
            )
            .first
        )

    def switch_to_register_mode(self) -> None:
        toggle = (
            self.page.get_by_role("tab", name=re.compile(r"registr|crear cuenta|sign up", re.I))
            .or_(self.page.get_by_role("button", name=re.compile(r"registr|crear cuenta|sign up", re.I)))
            .or_(self.page.get_by_role("link", name=re.compile(r"registr|crear cuenta|sign up", re.I)))
            .first
        )
        toggle.click()

    def login_ui(self, email: str = "examine", password: str = "password") -> None:
        from playwright.sync_api import expect

        expect(self.auth_email_input()).to_be_visible(timeout=8000)
        self.auth_email_input().fill(email)
        self.auth_password_input().fill(password)
        with self.page.expect_response(
            lambda r: "/api/auth/login" in r.url and r.request.method == "POST",
            timeout=10000,
        ) as resp_info:
            self.auth_submit_button().click()
        assert resp_info.value.status == 200, (
            f"UI login failed with status {resp_info.value.status}"
        )
        expect(self.header()).to_be_visible(timeout=8000)
        expect(self.logout_button()).to_be_visible(timeout=8000)

    def register_ui(
        self,
        email: str,
        password: str,
        name: str | None = None,
    ) -> None:
        from playwright.sync_api import expect

        self.switch_to_register_mode()
        expect(self.auth_email_input()).to_be_visible(timeout=5000)
        if name is not None and self.auth_name_input().count() > 0:
            try:
                if self.auth_name_input().is_visible():
                    self.auth_name_input().fill(name)
            except Exception:
                pass
        self.auth_email_input().fill(email)
        self.auth_password_input().fill(password)
        with self.page.expect_response(
            lambda r: "/api/auth/register" in r.url and r.request.method == "POST",
            timeout=10000,
        ) as resp_info:
            self.auth_submit_button().click()
        assert resp_info.value.status == 201, (
            f"UI register failed with status {resp_info.value.status}"
        )
        expect(self.header()).to_be_visible(timeout=8000)

    # ---------- 2. Header-Only Navigation ----------

    def header(self) -> Any:
        return self.page.locator(
            "header:not(main *, section *, article *, aside *, nav *, dialog *)"
        ).first

    def board_switcher(self) -> Any:
        h = self.header()
        sel = h.locator("select").first
        if sel.count() > 0:
            return sel
        combo = h.get_by_role("combobox").first
        if combo.count() > 0:
            return combo
        return (
            h.get_by_role("button", name=re.compile(r"tablero|board", re.I))
            .filter(
                has_not_text=re.compile(
                    r"\+|nuevo|new|crear|create|eliminar|borrar|delete|filtros|filters|salir|logout",
                    re.I,
                )
            )
            .first
        )

    def new_board_button(self) -> Any:
        h = self.header()
        return h.get_by_role(
            "button",
            name=re.compile(r"(\+\s*tablero|nuevo tablero|new board|\+\s*board|crear tablero)", re.I),
        ).first

    def filters_toggle_button(self) -> Any:
        h = self.header()
        return h.get_by_role("button", name=re.compile(r"filtros|filters", re.I)).first

    def logout_button(self) -> Any:
        h = self.header()
        return h.get_by_role(
            "button", name=re.compile(r"salir|cerrar sesión|logout|sign out", re.I)
        ).first

    def select_board_by_title(self, board_title: str) -> None:
        switcher = self.board_switcher()
        tag = switcher.evaluate("el => el.tagName.toLowerCase()")
        if tag == "select":
            switcher.select_option(label=board_title)
        else:
            switcher.click()
            self.page.get_by_role("option", name=board_title).or_(
                self.page.get_by_role("menuitem", name=board_title)
            ).or_(self.page.get_by_text(board_title, exact=True)).first.click()

    # ---------- 3. FilterBar ----------

    def filter_search_input(self) -> Any:
        return (
            self.page.locator('input[type="search"]')
            .or_(self.page.get_by_placeholder(re.compile(r"buscar|filtrar|search|filter|texto", re.I)))
            .or_(self.page.get_by_label(re.compile(r"buscar|search|texto|query", re.I)))
            .first
        )

    def filter_clear_button(self) -> Any:
        return self.page.get_by_role(
            "button", name=re.compile(r"limpiar|borrar filtros|restablecer|clear|reset", re.I)
        ).first

    # ---------- 4. Columns & Cards ----------

    _COLUMN_ITEM_SELECTOR = (
        ":is([data-column-id], section, [role='region'], [class*='column' i])"
        ":not(header):not(header *)"
        ":not(dialog):not(dialog *)"
        ":not(.board-columns):not(.columns)"
        ":not([class*='columns' i]):not([class*='container' i]):not([class*='wrapper' i])"
        ":not([class*='board' i]):not([class*='cards' i]):not([class*='body' i])"
        ":not([class*='header' i]):not([class*='footer' i])"
        ":not(:has([data-column-id], section))"
        ":not([data-column-id] *):not(section *)"
    )

    _CARD_ITEM_SELECTOR = (
        ":is([data-card-id], article, [draggable='true'], [role='listitem'], [class*='card-item' i], [class*='card' i])"
        ":not(header):not(header *)"
        ":not(dialog):not(dialog *)"
        ":not(select):not(option)"
        ":not(button:not([data-card-id]))"
        ":not([role='list'])"
        ":not(.column-cards):not(.card-list):not(.cards)"
        ":not([class*='cards' i]):not([class*='list' i]):not([class*='container' i])"
        ":not([class*='wrapper' i]):not([class*='column' i])"
        ":not(:has([data-card-id], article, [draggable='true']))"
        ":not([data-card-id] *):not(article *)"
    )

    def column_by_title(self, title: str) -> Any:
        root = self.page.locator("main").or_(self.page.locator("body")).first
        return (
            root.locator(self._COLUMN_ITEM_SELECTOR)
            .filter(has=root.get_by_text(title, exact=True))
            .first
        )

    def add_column_trigger(self) -> Any:
        return (
            self.page.get_by_role(
                "button",
                name=re.compile(r"\+?\s*(nueva\s+|añadir\s+|agregar\s+)?(columna|lista)|add (column|list)", re.I),
            )
            .or_(self.page.get_by_placeholder(re.compile(r"(nueva\s+)?(columna|lista)|column|list", re.I)))
            .first
        )

    def card_by_title(self, title: str, scope: Any = None) -> Any:
        root = scope if scope is not None else self.page.locator("main").or_(self.page.locator("body")).first
        return root.locator(self._CARD_ITEM_SELECTOR).filter(has_text=title).first

    def open_card_detail(self, title: str) -> Any:
        from playwright.sync_api import expect

        card = self.card_by_title(title)
        expect(card).to_be_visible(timeout=8000)
        title_el = (
            card.locator("h1, h2, h3, h4, h5, h6, [class*='title' i], span, p")
            .filter(has_text=title)
            .first
        )
        if title_el.count() > 0 and title_el.is_visible():
            title_el.click()
        else:
            card.click()
        modal = self.card_detail_modal()
        expect(modal).to_be_visible(timeout=5000)
        return modal

    # ---------- 5. Card Detail Modal ----------

    def card_detail_modal(self) -> Any:
        return (
            self.page.locator('dialog[open]:not([role="alertdialog"])')
            .or_(self.page.get_by_role("dialog"))
            .last
        )

    def markdown_edit_tab(self, modal: Any) -> Any:
        return (
            modal.get_by_role("tab", name=re.compile(r"editar|escribir|markdown|edit|write", re.I))
            .or_(modal.get_by_role("button", name=re.compile(r"editar|escribir|edit|write", re.I)))
            .first
        )

    def markdown_preview_tab(self, modal: Any) -> Any:
        return (
            modal.get_by_role("tab", name=re.compile(r"vista previa|previsualizar|preview", re.I))
            .or_(modal.get_by_role("button", name=re.compile(r"vista previa|previsualizar|preview", re.I)))
            .first
        )

    def markdown_textarea(self, modal: Any) -> Any:
        return (
            modal.get_by_label(re.compile(r"descripción|markdown|description", re.I))
            .or_(modal.locator("textarea"))
            .first
        )

    def color_swatch(self, modal: Any, color_key: str) -> Any:
        labels = {
            "none": r"ninguno|sin color|none",
            "navy": r"navy|marino|azul marino",
            "steel": r"steel|acero",
            "slate": r"slate|pizarra|gris",
            "sage": r"sage|salvia|verde",
            "amber": r"amber|ámbar|ocre",
            "burgundy": r"burgundy|burdeos|vino",
            "plum": r"plum|ciruela|morado",
        }
        pat = re.compile(labels.get(color_key, color_key), re.I)
        interactive_attr = (
            f'button[data-color="{color_key}"], '
            f'[role="radio"][data-color="{color_key}"], '
            f'[role="button"][data-color="{color_key}"], '
            f'input[type="radio"][value="{color_key}"], '
            f'input[type="radio"][data-color="{color_key}"], '
            f'button[value="{color_key}"], '
            f'label[data-color="{color_key}"]'
        )
        return (
            modal.locator(interactive_attr)
            .or_(modal.get_by_role("button", name=pat))
            .or_(modal.get_by_role("radio", name=pat))
            .first
        )

    def set_card_color_and_persist(
        self, modal: Any, card_id: str, color_key: str, api: APIClient
    ) -> None:
        """Select a card color via swatch or select, supporting auto-save or explicit Save."""
        from playwright.sync_api import expect

        swatch = self.color_swatch(modal, color_key)
        if swatch.count() > 0 and swatch.is_visible():
            swatch.click()
        else:
            color_sel = modal.locator(f'select:has(option[value="{color_key}"])').first
            expect(color_sel).to_be_visible(timeout=5000)
            color_sel.select_option(color_key)

        deadline = time.monotonic() + 2.0
        while time.monotonic() < deadline:
            if api.get(f"/api/cards/{card_id}").json()["card"]["color"] == color_key:
                return
            time.sleep(0.1)

        save_btn = modal.get_by_role(
            "button", name=re.compile(r"guardar|save|actualizar|aplicar", re.I)
        ).first
        expect(save_btn).to_be_visible(timeout=5000)
        with self.page.expect_response(
            lambda r: f"/api/cards/{card_id}" in r.url and r.request.method == "PATCH",
            timeout=8000,
        ) as patch_resp:
            save_btn.click()
        assert patch_resp.value.status == 200
        assert api.get(f"/api/cards/{card_id}").json()["card"]["color"] == color_key

    def emoji_picker_trigger(self, modal: Any) -> Any:
        return modal.get_by_role(
            "button", name=re.compile(r"emoji|emoticon|añadir emoji|agregar emoji|😀|🙂", re.I)
        ).first

    def file_upload_input(self, modal: Any) -> Any:
        return modal.locator('input[type="file"]').first

    def link_url_input(self, modal: Any) -> Any:
        return (
            modal.locator('input[type="url"]')
            .or_(modal.get_by_placeholder(re.compile(r"https?://|url|enlace|link", re.I)))
            .or_(modal.get_by_label(re.compile(r"url|enlace|link", re.I)))
            .first
        )

    def link_title_input(self, modal: Any) -> Any:
        return (
            modal.get_by_placeholder(
                re.compile(r"título.*(enlace|link)|etiqueta|texto.*enlace|link title|nombre.*enlace", re.I)
            )
            .or_(modal.get_by_label(re.compile(r"título.*(enlace|link)|etiqueta|link title", re.I)))
            .first
        )

    def task_add_input(self, modal: Any) -> Any:
        return (
            modal.get_by_placeholder(
                re.compile(r"(nueva|añadir|agregar)\s+(tarea|subtarea)|add task|new task|tarea", re.I)
            )
            .or_(modal.get_by_label(re.compile(r"(nueva|añadir)\s+tarea|task", re.I)))
            .first
        )

    def task_checkboxes(self, modal: Any) -> Any:
        return modal.locator('input[type="checkbox"]')

    def task_checkbox_by_title(self, modal: Any, task_title: str) -> Any:
        by_role = modal.get_by_role(
            "checkbox", name=re.compile(re.escape(task_title), re.I)
        ).first
        if by_role.count() > 0:
            return by_role
        return (
            modal.locator("label, li, tr, div")
            .filter(has_text=task_title)
            .filter(has=modal.locator('input[type="checkbox"]'))
            .last.locator('input[type="checkbox"]')
            .first
        )

    def relation_type_select(self, modal: Any) -> Any:
        return (
            modal.locator("select")
            .filter(
                has=modal.locator(
                    'option[value="blocks"], option[value="depends_on"], option[value="relates_to"]'
                )
            )
            .or_(modal.get_by_label(re.compile(r"tipo.*relación|relación|relation type", re.I)))
            .first
        )

    def relation_target_select(self, modal: Any) -> Any:
        return (
            modal.get_by_label(
                re.compile(r"tarjeta destino|tarjeta relacionada|target card|card", re.I)
            )
            .or_(modal.locator("select").filter(has_not=modal.locator('option[value="blocks"]')))
            .first
        )

    def relation_jump_control(self, modal: Any, target_title: str) -> Any:
        return modal.locator("a, button").filter(has_text=target_title).first

    def card_delete_button(self, modal: Any) -> Any:
        specific = modal.get_by_role(
            "button",
            name=re.compile(r"eliminar tarjeta|borrar tarjeta|delete card", re.I),
        ).first
        if specific.count() > 0:
            return specific
        scoped = modal.locator(
            'button:not([class*="relation" i] *):not([class*="task" i] *)'
            ':not([class*="link" i] *):not([class*="attachment" i] *)'
            ':not(li *):not(ul *):not(ol *)'
        ).filter(has_text=re.compile(r"^\s*(eliminar|borrar|delete)\s*$", re.I))
        if scoped.count() > 0:
            return scoped.first
        return modal.get_by_role(
            "button",
            name=re.compile(
                r"eliminar tarjeta|borrar tarjeta|delete card|^(eliminar|borrar|delete)$",
                re.I,
            ),
        ).first

    # ---------- 6. Custom Dialogs (Confirm / Notice / Session Warning) ----------

    def alert_dialog(self) -> Any:
        return (
            self.page.get_by_role("alertdialog")
            .or_(self.page.locator('dialog[open][role="alertdialog"]'))
            .first
        )

    def confirm_dialog_accept(self, dialog: Any) -> Any:
        return dialog.get_by_role(
            "button",
            name=re.compile(
                r"^(eliminar|borrar|confirmar|aceptar|sí|delete|confirm|ok)$|eliminar|confirmar",
                re.I,
            ),
        ).first

    def confirm_dialog_cancel(self, dialog: Any) -> Any:
        return dialog.get_by_role(
            "button", name=re.compile(r"cancelar|cancel|\bno\b|cerrar|close", re.I)
        ).first

    def session_warning_dialog(self) -> Any:
        return (
            self.page.locator('dialog[open], [role="alertdialog"], [role="dialog"]')
            .filter(has_text=re.compile(r"\b\d{2}:\d{2}\b"))
            .first
        )

    def session_extend_button(self, dialog: Any) -> Any:
        return dialog.get_by_role(
            "button", name=re.compile(r"continuar|extender|mantener|seguir|extend|stay", re.I)
        ).first

    def session_logout_now_button(self, dialog: Any) -> Any:
        return dialog.get_by_role(
            "button", name=re.compile(r"cerrar sesión|salir ahora|logout|sign out", re.I)
        ).first

    # ---------- 7. Toasts ----------

    def toasts(self) -> Any:
        return self.page.locator(
            ':is([role="status"], [role="alert"], [class*="toast" i], [aria-live="polite"] > *, [aria-live="assertive"] > *)'
            ':not(header):not(header *)'
            ':not([class*="toast-container" i]):not([class*="toast-stack" i]):not([class*="toasts" i])'
        )

    # ---------- 8. Computed-Style & Security DOM Audits ----------

    def audit_header_only_nav(self, expected_email: str | None = None) -> dict[str, Any]:
        res = self.page.evaluate(HEADER_AUDIT_JS)
        assert res["headerCount"] == 1, f"Expected exactly 1 visible top-level <header>, got: {res}"
        hdr = res["header"]
        assert 0 <= hdr["top"] < 50, f"Header must be pinned near top: {hdr}"
        assert hdr["width"] >= res["vw"] * 0.85, f"Header width too narrow: {hdr}"
        assert 36 <= hdr["height"] <= 140, f"Unexpected header height: {hdr}"
        assert hdr["controls"] >= 3, f"Header must own global controls (>=3): {hdr}"
        if expected_email:
            assert expected_email.lower() in hdr["text"].lower(), (
                f"Expected user email {expected_email!r} in header text: {hdr['text']!r}"
            )
        assert res["sidebars"] == [], (
            f"Forbidden sidebar/aside navigation detected outside <header>: {res['sidebars']}"
        )
        return res

    def audit_border_line_system(self) -> dict[str, Any]:
        res = self.page.evaluate(BORDER_LINE_AUDIT_JS)
        assert res["headers"], "Expected visible <header> in border-line audit"
        assert res["headers"][0]["hairlineCount"] >= 1, (
            f"Header should have a 1px solid hairline border: {res['headers'][0]}"
        )

        # Check no chunky borders (>4.5px) anywhere inspected
        for group_name, items in res.items():
            for item in items:
                assert item["excessiveBorders"] == 0, (
                    f"Chunky border (>4.5px) in {group_name}: {item}"
                )
                if group_name in ("headers", "buttons", "cardsOrSections"):
                    assert item["maxShadowBlur"] <= 12, (
                        f"Heavy drop shadow (blur>{12}px) violates flat border-line aesthetic "
                        f"in {group_name}: {item}"
                    )

        # Majority of visible buttons/inputs/cards should use 1px solid hairline borders
        structural = res["cardsOrSections"] + res["inputs"]
        if structural:
            hairline_ratio = sum(1 for x in structural if x["hairlineCount"] >= 1) / len(structural)
            assert hairline_ratio >= 0.5, (
                f"Expected >=50% of structural elements to have 1px solid hairlines, "
                f"got {hairline_ratio:.2f}: {structural}"
            )
        assert any(b["hairlineCount"] >= 1 for b in res["buttons"]), (
            f"Expected at least one button with 1px solid hairline border: {res['buttons']}"
        )
        return res

    def audit_sober_navy_palette(self) -> dict[str, Any]:
        res = self.page.evaluate(PALETTE_AUDIT_JS)
        bg = parse_rgba(res["bodyBg"])
        if bg is None or bg[3] == 0:
            bg = parse_rgba(res["htmlBg"])
        assert bg is not None, f"Could not parse body/html background color: {res}"
        _, bg_s, bg_l = rgb_to_hsl(bg[0], bg[1], bg[2])
        assert bg_l >= 0.88 and bg_s <= 0.30, (
            f"Expected sober light neutral canvas (L>=0.88, S<=0.30), got rgba={bg} "
            f"(S={bg_s:.2f}, L={bg_l:.2f})"
        )

        found_navy_accent = False
        neon_offenders: list[tuple[str, str, tuple[float, float, float]]] = []

        for item in res["chromeColors"]:
            for prop in ("bg", "fg", "border"):
                rgba = parse_rgba(item.get(prop, ""))
                if not rgba or rgba[3] < 0.8:
                    continue
                h, s, l = rgb_to_hsl(rgba[0], rgba[1], rgba[2])
                if 195.0 <= h <= 248.0 and 0.15 <= s <= 0.72 and 0.10 <= l <= 0.58:
                    found_navy_accent = True
                if prop == "bg" and s > 0.85 and 0.38 <= l <= 0.72:
                    neon_offenders.append((item["tag"], item["text"], (h, s, l)))

        assert found_navy_accent, (
            "Expected muted royal/navy blue accent in visible header/button chrome "
            f"(H in [195..248], S in [0.15..0.72], L in [0.10..0.58]); inspected={res['chromeColors'][:8]}"
        )
        assert neon_offenders == [], (
            f"Garish/neon chrome background(s) violate sober palette: {neon_offenders}"
        )
        return res

    def audit_xss_dom(self) -> dict[str, Any]:
        res = self.page.evaluate(XSS_AUDIT_JS)
        assert res["xssGlobal"] is None, f"Stored XSS executed! window.__xss={res['xssGlobal']!r}"
        assert res["scripts"] == 0, f"Raw <script> tag(s) injected into DOM: {res}"
        assert res["inlineHandlers"] == [], f"Inline on* event handler(s) in DOM: {res['inlineHandlers']}"
        assert res["dangerousAnchors"] == [], (
            f"Dangerous javascript:/data:/vbscript: anchor(s) in DOM: {res['dangerousAnchors']}"
        )
        for anchor in res["externalAnchors"]:
            assert anchor["target"] == "_blank", (
                f"External anchor missing target='_blank': {anchor}"
            )
            assert "noopener" in anchor["rel"], (
                f"External anchor missing rel='noopener': {anchor}"
            )
        return res

    def audit_zero_external_cdn_tags(self) -> list[str]:
        external = self.page.evaluate(EXTERNAL_CDN_TAGS_JS)
        assert external == [], f"External CDN <script>/<link> tags found in DOM: {external}"
        return external
