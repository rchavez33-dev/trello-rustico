"""Pytest fixtures for Trello Rústico opaque-box E2E test suite."""

from __future__ import annotations

import glob
import importlib.util
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any, Callable, Iterator

import pytest

# Ensure e2e/ is importable regardless of pytest working directory
E2E_DIR = Path(__file__).resolve().parent
if str(E2E_DIR) not in sys.path:
    sys.path.insert(0, str(E2E_DIR))

# Defensive fallback so BOTH ./e2e/run_e2e.sh AND bare `pytest e2e/` can import playwright
if importlib.util.find_spec("playwright") is None:
    for pattern in (
        "/opt/pyenv/versions/3.12.*/lib/python3.12/site-packages",
        "/opt/pyenv/versions/*/lib/python*/site-packages",
    ):
        for candidate in sorted(glob.glob(pattern), reverse=True):
            if candidate not in sys.path and os.path.isdir(candidate):
                sys.path.append(candidate)
        if importlib.util.find_spec("playwright") is not None:
            break

os.environ.setdefault("PLAYWRIGHT_BROWSERS_PATH", "/opt/ms-playwright")

from helpers import PageGuard, REPO_ROOT, ServerProcess  # noqa: E402


# Track per-item outcome so teardown assertions don't mask primary test failures
@pytest.hookimpl(tryfirst=True, hookwrapper=True)
def pytest_runtest_makereport(item: pytest.Item, call: pytest.CallInfo[Any]):
    outcome = yield
    rep = outcome.get_result()
    setattr(item, f"rep_{rep.when}", rep)


# ---------------------------------------------------------------------------
# Lazy Server Binary Builder / Resolver
# ---------------------------------------------------------------------------


@pytest.fixture(scope="session")
def server_binary() -> Iterator[Path]:
    """Resolve TRELLO_E2E_BIN or build ./cmd/server once per test session.

    Lazy: only invoked when a test requests a server fixture, so `--collect-only`
    and `@pytest.mark.harness` self-checks work without a Go server binary.
    """
    env_bin = os.environ.get("TRELLO_E2E_BIN", "").strip()
    if env_bin:
        bin_path = Path(env_bin).resolve()
        if not bin_path.is_file() or not os.access(bin_path, os.X_OK):
            raise RuntimeError(
                f"TRELLO_E2E_BIN={env_bin!r} does not point to an executable file"
            )
        yield bin_path
        return

    tmp_dir = Path(tempfile.mkdtemp(prefix="trello_e2e_bin_"))
    try:
        out_bin = tmp_dir / "trello-server"
        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"

        proc = subprocess.run(
            ["go", "build", "-o", str(out_bin), "./cmd/server"],
            cwd=str(REPO_ROOT),
            env=env,
            capture_output=True,
            text=True,
            check=False,
        )
        if proc.returncode != 0:
            raise RuntimeError(
                "Failed to build trello-server via `CGO_ENABLED=0 go build ./cmd/server`.\n"
                f"Exit code: {proc.returncode}\n"
                f"STDOUT:\n{proc.stdout}\nSTDERR:\n{proc.stderr}"
            )

        yield out_bin
    finally:
        shutil.rmtree(tmp_dir, ignore_errors=True)


# ---------------------------------------------------------------------------
# Isolated Server Profile Fixtures
# ---------------------------------------------------------------------------


@pytest.fixture
def standard_server(server_binary: Path) -> Iterator[ServerProcess]:
    srv = ServerProcess(
        binary_path=server_binary,
        idle_warning=300,
        idle_grace=60,
        max_upload_bytes=5242880,
        pbkdf2_iterations=1000,
        cookie_secure=False,
        seed_demo=True,
        login_rate_limit=0,
    )
    try:
        srv.start()
        yield srv
    finally:
        srv.stop()


@pytest.fixture
def fast_idle_server(server_binary: Path) -> Iterator[ServerProcess]:
    srv = ServerProcess(
        binary_path=server_binary,
        idle_warning=3,
        idle_grace=3,
        max_upload_bytes=5242880,
        pbkdf2_iterations=1000,
        cookie_secure=False,
        seed_demo=True,
        login_rate_limit=0,
    )
    try:
        srv.start()
        yield srv
    finally:
        srv.stop()


@pytest.fixture
def rate_limit_server(server_binary: Path) -> Iterator[ServerProcess]:
    srv = ServerProcess(
        binary_path=server_binary,
        idle_warning=300,
        idle_grace=60,
        max_upload_bytes=5242880,
        pbkdf2_iterations=1000,
        cookie_secure=False,
        seed_demo=True,
        login_rate_limit=5,
    )
    try:
        srv.start()
        yield srv
    finally:
        srv.stop()


@pytest.fixture
def no_seed_server(server_binary: Path) -> Iterator[ServerProcess]:
    srv = ServerProcess(
        binary_path=server_binary,
        idle_warning=300,
        idle_grace=60,
        max_upload_bytes=5242880,
        pbkdf2_iterations=1000,
        cookie_secure=False,
        seed_demo=False,
        login_rate_limit=0,
    )
    try:
        srv.start()
        yield srv
    finally:
        srv.stop()


@pytest.fixture
def small_upload_server(server_binary: Path) -> Iterator[ServerProcess]:
    srv = ServerProcess(
        binary_path=server_binary,
        idle_warning=300,
        idle_grace=60,
        max_upload_bytes=1024,
        pbkdf2_iterations=1000,
        cookie_secure=False,
        seed_demo=True,
        login_rate_limit=0,
    )
    try:
        srv.start()
        yield srv
    finally:
        srv.stop()


@pytest.fixture
def cookie_secure_server(server_binary: Path) -> Iterator[ServerProcess]:
    srv = ServerProcess(
        binary_path=server_binary,
        idle_warning=300,
        idle_grace=60,
        max_upload_bytes=5242880,
        pbkdf2_iterations=1000,
        cookie_secure=True,
        seed_demo=True,
        login_rate_limit=0,
    )
    try:
        srv.start()
        yield srv
    finally:
        srv.stop()


@pytest.fixture
def restartable_server_factory(
    server_binary: Path,
) -> Iterator[Callable[..., ServerProcess]]:
    """Factory spawning ServerProcess instances with shared/managed cleanup."""
    active: list[ServerProcess] = []
    created_dirs: list[Path] = []

    def _spawn(
        *,
        data_dir: str | Path | None = None,
        idle_warning: int = 300,
        idle_grace: int = 60,
        max_upload_bytes: int = 5242880,
        pbkdf2_iterations: int = 1000,
        cookie_secure: bool = False,
        seed_demo: bool = True,
        login_rate_limit: int = 0,
    ) -> ServerProcess:
        if data_dir is None:
            d = Path(tempfile.mkdtemp(prefix="trello_e2e_persist_"))
            created_dirs.append(d)
        else:
            d = Path(data_dir)
        srv = ServerProcess(
            binary_path=server_binary,
            data_dir=d,
            idle_warning=idle_warning,
            idle_grace=idle_grace,
            max_upload_bytes=max_upload_bytes,
            pbkdf2_iterations=pbkdf2_iterations,
            cookie_secure=cookie_secure,
            seed_demo=seed_demo,
            login_rate_limit=login_rate_limit,
        )
        active.append(srv)
        srv.start()
        return srv

    try:
        yield _spawn
    finally:
        for srv in active:
            srv.stop(cleanup_data_dir=False)
        for d in created_dirs:
            shutil.rmtree(d, ignore_errors=True)


# ---------------------------------------------------------------------------
# Playwright Headless Chrome Fixtures
# ---------------------------------------------------------------------------


@pytest.fixture(scope="session")
def browser() -> Iterator[Any]:
    """Launch headless Google Chrome (or Playwright bundled Chromium fallback)."""
    from playwright.sync_api import sync_playwright

    chrome_path = os.environ.get("CHROME_EXECUTABLE", "/usr/bin/google-chrome")
    launch_kwargs: dict[str, Any] = {
        "headless": True,
        "args": ["--no-sandbox", "--disable-gpu"],
    }
    if chrome_path and os.path.exists(chrome_path) and os.access(chrome_path, os.X_OK):
        launch_kwargs["executable_path"] = chrome_path

    pw = sync_playwright().start()
    br = pw.chromium.launch(**launch_kwargs)
    try:
        yield br
    finally:
        try:
            br.close()
        finally:
            pw.stop()


@pytest.fixture
def guarded_page(
    browser: Any, request: pytest.FixtureRequest
) -> Iterator[tuple[Any, PageGuard]]:
    """Fresh isolated browser context + page + PageGuard asserting clean teardown."""
    context = browser.new_context(viewport={"width": 1440, "height": 900})
    page = context.new_page()
    guard = PageGuard(page)
    try:
        yield page, guard
    finally:
        try:
            context.close()
        finally:
            rep_call = getattr(request.node, "rep_call", None)
            test_failed = rep_call is not None and rep_call.failed
            if guard.check_on_teardown and not test_failed:
                guard.assert_clean()


@pytest.fixture
def guarded_page_factory(
    browser: Any, request: pytest.FixtureRequest
) -> Iterator[Callable[..., tuple[Any, PageGuard]]]:
    """Factory creating isolated (page, PageGuard) pairs within a single test."""
    opened: list[tuple[Any, PageGuard]] = []

    def _open(
        base_url: str | None = None,
        *,
        width: int = 1440,
        height: int = 900,
    ) -> tuple[Any, PageGuard]:
        ctx = browser.new_context(viewport={"width": width, "height": height})
        pg = ctx.new_page()
        gd = PageGuard(pg, base_url=base_url)
        opened.append((ctx, gd))
        return pg, gd

    try:
        yield _open
    finally:
        rep_call = getattr(request.node, "rep_call", None)
        test_failed = rep_call is not None and rep_call.failed
        first_err: Exception | None = None
        for ctx, gd in opened:
            try:
                ctx.close()
            except Exception:
                pass
            if gd.check_on_teardown and not test_failed:
                try:
                    gd.assert_clean()
                except Exception as exc:
                    if first_err is None:
                        first_err = exc
        if first_err is not None:
            raise first_err
