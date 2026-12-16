"""Startup compatibility through the application and real CLI processes."""

from contextlib import contextmanager
from pathlib import Path
import sqlite3

from fastapi.testclient import TestClient

from ehv_organizer.app import create_app
from ehv_organizer.database import init_db, make_engine, make_session_factory
from ehv_organizer.models import Manga, Series


def seed_database(path: Path, *, legacy: bool = False) -> None:
    engine = make_engine(path)
    init_db(engine)
    with make_session_factory(engine)() as session:
        series = Series(name="保留系列", target_folder="作者")
        series.mangas.append(Manga(
            gid="ehv:101", title="保留标题", source_path="/unused/source",
            target_folder="作者", notes="保留备注", is_special=False,
        ))
        session.add(series)
        session.commit()
    engine.dispose()
    if legacy:
        with sqlite3.connect(path) as connection:
            connection.execute("ALTER TABLE manga DROP COLUMN is_special")


def test_startup_upgrades_legacy_database_before_serving_manga(config):
    seed_database(config.database_path, legacy=True)
    app = create_app(config._path)
    try:
        with TestClient(app) as client:
            listing = client.get("/api/manga")
            assert listing.status_code == 200
            assert listing.json()["total"] == 1
            detail = client.get("/api/manga/ehv:101")
            assert detail.status_code == 200
            assert detail.json()["is_special"] is False
            assert detail.json()["notes"] == "保留备注"
            assert detail.json()["series"][0]["name"] == "保留系列"
            tree = client.get("/api/tree")
            assert tree.status_code == 200
            assert "保留标题" in tree.text
    finally:
        app.state.engine.dispose()
    with sqlite3.connect(config.database_path) as connection:
        column = next(row for row in connection.execute("PRAGMA table_info(manga)") if row[1] == "is_special")
        assert column[3] == 1  # NOT NULL, including legacy rows


def test_fresh_and_repeated_startup_preserve_special_values(config):
    app = create_app(config._path)
    with TestClient(app) as client:
        assert client.get("/api/manga").json()["total"] == 0
    with app.state.SessionLocal() as session:
        series = Series(name="特典系列")
        series.mangas.extend([
            Manga(gid="ehv:1", title="特典", source_path="/unused/1", is_special=True),
            Manga(gid="ehv:2", title="普通", source_path="/unused/2", is_special=False),
        ])
        session.add(series)
        session.commit()
    app.state.engine.dispose()
    for _ in range(2):
        app = create_app(config._path)
        try:
            with TestClient(app) as client:
                assert client.get("/api/manga/ehv:1").json()["is_special"] is True
                assert client.get("/api/manga/ehv:2").json()["is_special"] is False
        finally:
            app.state.engine.dispose()


def test_migration_failure_aborts_startup(config, monkeypatch):
    import pytest

    seed_database(config.database_path, legacy=True)
    connect = sqlite3.connect

    def deny_schema_change(*args, **kwargs):
        connection = connect(*args, **kwargs)
        connection.set_authorizer(lambda action, *_: (
            sqlite3.SQLITE_DENY if action == sqlite3.SQLITE_ALTER_TABLE else sqlite3.SQLITE_OK
        ))
        return connection

    monkeypatch.setattr(sqlite3, "connect", deny_schema_change)
    with pytest.raises(sqlite3.DatabaseError, match="not authorized"):
        create_app(config._path)
    with connect(config.database_path) as connection:
        assert connection.execute("SELECT title FROM manga").fetchone()[0] == "保留标题"


# Copy the package so its default data/config.yaml also lives under tmp_path.
# Neither successful nor deliberately broken CLI runs can reach the user's data.
def cli_workspace(tmp_path):
    import shutil
    import yaml
    import ehv_organizer

    root = tmp_path / "runtime"
    package = root / "src" / "ehv_organizer"
    shutil.copytree(Path(ehv_organizer.__file__).parent, package,
                    ignore=shutil.ignore_patterns("__pycache__"))
    configs = {}
    for name in ("default", "selected"):
        db_path = root / f"{name}.db"
        seed_database(db_path, legacy=True)
        config_path = root / ("data/config.yaml" if name == "default" else "selected.yaml")
        config_path.parent.mkdir(parents=True, exist_ok=True)
        config_path.write_text(yaml.safe_dump({"paths": {
            "database": str(db_path),
            "ehviewer_download": str(root / f"{name}-source"),
            "kavita_library": str(root / f"{name}-library"),
        }}))
        configs[name] = (config_path, db_path)
    runner = root / "run_cli.py"
    runner.write_text("from ehv_organizer import main\nif __name__ == '__main__':\n    main()\n")
    return root, package, runner, configs


def wait_for_server(process, client, log_path, *, starts=1):
    import time
    import httpx

    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        logs = log_path.read_text()
        assert process.poll() is None, logs
        if logs.count("Application startup complete.") >= starts:
            try:
                response = client.get("/api/config")
                if response.status_code == 200:
                    return response.json()["data"]
            except httpx.TransportError:
                pass
        time.sleep(0.1)
    raise AssertionError(f"CLI did not start/reload in time:\n{log_path.read_text()}")


@contextmanager
def running_cli(root, runner, *, config_path=None, reload=False):
    import os
    import signal
    import socket
    import subprocess
    import sys
    import httpx

    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    command = [sys.executable, str(runner), "--host", "127.0.0.1", "--port", str(port)]
    if config_path:
        command.extend(["--config", str(config_path)])
    if reload:
        command.append("--reload")
    env = dict(os.environ, PYTHONPATH=str(root / "src"), WATCHFILES_FORCE_POLLING="true")
    env.pop("EHV_ORGANIZER_CONFIG", None)
    log_path = root / "server.log"
    with log_path.open("w") as log:
        process = subprocess.Popen(command, cwd=root, env=env, stdout=log,
                                   stderr=subprocess.STDOUT, start_new_session=True)
        try:
            with httpx.Client(base_url=f"http://127.0.0.1:{port}", timeout=0.5) as client:
                yield process, client, log_path
        finally:
            if process.poll() is None:
                os.killpg(process.pid, signal.SIGTERM)
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    os.killpg(process.pid, signal.SIGKILL)
                    process.wait(timeout=5)


def test_cli_uses_explicit_config_and_leaves_default_database_untouched(tmp_path):
    root, _, runner, configs = cli_workspace(tmp_path)
    selected_config, selected_db = configs["selected"]
    default_config, default_db = configs["default"]
    before = default_db.read_bytes(), default_config.read_bytes()
    with running_cli(root, runner, config_path=selected_config) as (process, client, log):
        data = wait_for_server(process, client, log)
        assert data["paths"]["database"] == str(selected_db)
        assert data["paths"]["ehviewer_download"] == str(root / "selected-source")
        assert data["paths"]["kavita_library"] == str(root / "selected-library")
        assert client.get("/api/manga/ehv:101").json()["is_special"] is False
    assert (default_db.read_bytes(), default_config.read_bytes()) == before


def test_cli_without_config_uses_default_database(tmp_path):
    root, _, runner, configs = cli_workspace(tmp_path)
    _, default_db = configs["default"]
    _, selected_db = configs["selected"]
    before = selected_db.read_bytes()
    with running_cli(root, runner) as (process, client, log):
        data = wait_for_server(process, client, log)
        assert data["paths"]["database"] == str(default_db)
        assert client.get("/api/manga/ehv:101").json()["is_special"] is False
    assert selected_db.read_bytes() == before


def test_cli_reload_retains_selected_config_and_never_initializes_default(tmp_path):
    import yaml

    root, package, runner, configs = cli_workspace(tmp_path)
    selected_config, selected_db = configs["selected"]
    default_config, default_db = configs["default"]
    default_db.unlink()  # Catch accidentally creating the default DB on either start.
    before = default_config.read_bytes()
    with running_cli(root, runner, config_path=selected_config, reload=True) as (process, client, log):
        data = wait_for_server(process, client, log)
        assert data["paths"]["database"] == str(selected_db)
        assert not default_db.exists()
        data["paths"]["kavita_library"] = str(root / "after-reload-library")
        selected_config.write_text(yaml.safe_dump(data))
        changed_module = package / "__init__.py"
        changed_module.write_text(changed_module.read_text() + "\n# Trigger a real development reload.\n")
        reloaded = wait_for_server(process, client, log, starts=2)
        assert reloaded["paths"]["database"] == str(selected_db)
        assert reloaded["paths"]["kavita_library"] == str(root / "after-reload-library")
        assert client.get("/api/manga/ehv:101").json()["is_special"] is False
    assert not default_db.exists()
    assert default_config.read_bytes() == before


def test_startup_normalizes_orphan_specials_once_and_preserves_old_cbz(config):
    engine = make_engine(config.database_path)
    init_db(engine)
    old_path = "作者/原特典.cbz"
    old_cbz = config.kavita_library_path / old_path
    old_cbz.parent.mkdir(parents=True)
    old_cbz.write_bytes(b"old archive stays untouched")
    with make_session_factory(engine)() as session:
        session.add(Manga(
            gid="ehv:901", title="遗留孤立特典", source_path="/unused/orphan",
            is_special=True, status="packed", packed_path=old_path,
        ))
        session.commit()
    engine.dispose()
    for iteration in range(2):
        app = create_app(config._path)
        try:
            with TestClient(app) as client:
                detail = client.get("/api/manga/ehv:901").json()
                assert detail["is_special"] is False
                assert detail["series"] == []
                assert detail["status"] == "organized"
                assert detail["packed_path"] == old_path
                assert old_cbz.read_bytes() == b"old archive stays untouched"
                saved = client.put("/api/manga/ehv:901", json={
                    "notes": "可继续保存", "is_special": detail["is_special"],
                })
                assert saved.status_code == 200
                if iteration:
                    assert detail["notes"] == "可继续保存"
        finally:
            app.state.engine.dispose()
